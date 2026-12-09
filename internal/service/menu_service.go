package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"portfolio-brian-backend/internal/repository"
)

var (
	menuKeyRegex = regexp.MustCompile(`^[a-z][a-z0-9_]{1,62}$`)

	allowedMenuIcons = map[string]struct{}{
		"layout-dashboard":   {},
		"user-round":         {},
		"briefcase":          {},
		"award":              {},
		"camera":             {},
		"git-branch":         {},
		"folder-kanban":      {},
		"link-2":             {},
		"users":              {},
		"shield":             {},
		"menu":               {},
		"settings":           {},
		"image":              {},
		"video":              {},
		"globe":              {},
		"bar-chart-3":        {},
		"file-text":          {},
		"folder":             {},
		"star":               {},
		"sparkles":           {},
		"lock":               {},
		"key-round":          {},
		"sliders-horizontal": {},
		"external-link":      {},
	}
)

// MenuRepository defines persistence operations needed by MenuService.
type MenuRepository interface {
	ListAllMenus(ctx context.Context, visibleOnly bool) ([]repository.AdminMenu, error)
	ListMenuRolesMap(ctx context.Context) (map[string][]repository.AdminMenuRoleRef, error)
	GetMenuByID(ctx context.Context, id string) (repository.AdminMenu, []repository.AdminMenuRoleRef, error)
	CreateMenu(ctx context.Context, m repository.AdminMenu, roleIDs []string) (repository.AdminMenu, []repository.AdminMenuRoleRef, error)
	UpdateMenu(ctx context.Context, m repository.AdminMenu, replaceRoles bool, roleIDs []string) (repository.AdminMenu, []repository.AdminMenuRoleRef, error)
	ReorderMenus(ctx context.Context, items []repository.MenuReorderItem) error
	DeleteMenu(ctx context.Context, id string) error
	ResetSystemMenuDefaults(ctx context.Context) error
}

// MenuValidationCatalog checks referenced permission codes, role IDs, and writes audit entries.
type MenuValidationCatalog interface {
	PermissionCodeExists(ctx context.Context, code string) (bool, error)
	ValidateRoleIDsExist(ctx context.Context, roleIDs []string) ([]repository.RoleSummary, error)
	CreateAuditLog(ctx context.Context, entry repository.AuditLogEntry) error
}

// AdminNavigationNode represents a resolved sidebar item or group ready for frontend rendering.
type AdminNavigationNode struct {
	ID           string                `json:"id"`
	MenuKey      string                `json:"menu_key"`
	Label        string                `json:"label"`
	IconKey      string                `json:"icon_key"`
	MenuType     string                `json:"menu_type"`
	RoutePath    *string               `json:"route_path"`
	OpenInNewTab bool                  `json:"open_in_new_tab"`
	SortOrder    int                   `json:"sort_order"`
	Children     []AdminNavigationNode `json:"children"`
}

// AdminNavigationResponse wraps the user's resolved sidebar navigation tree.
type AdminNavigationResponse struct {
	Items []AdminNavigationNode `json:"items"`
}

// AdminMenuConfigNode represents a full admin menu configuration row with role scopes and children.
type AdminMenuConfigNode struct {
	ID                     string                        `json:"id"`
	ParentID               *string                       `json:"parent_id"`
	MenuKey                string                        `json:"menu_key"`
	Label                  string                        `json:"label"`
	IconKey                string                        `json:"icon_key"`
	MenuType               string                        `json:"menu_type"`
	RoutePath              *string                       `json:"route_path"`
	OpenInNewTab           bool                          `json:"open_in_new_tab"`
	RequiredPermissionCode *string                       `json:"required_permission_code"`
	SortOrder              int                           `json:"sort_order"`
	IsVisible              bool                          `json:"is_visible"`
	IsSystem               bool                          `json:"is_system"`
	Roles                  []repository.AdminMenuRoleRef `json:"roles"`
	Children               []AdminMenuConfigNode         `json:"children"`
	CreatedAt              time.Time                     `json:"created_at"`
	UpdatedAt              time.Time                     `json:"updated_at"`
}

// CreateAdminMenuInput holds inputs for POST /api/admin/menus.
type CreateAdminMenuInput struct {
	MenuKey                string   `json:"menu_key"`
	ParentID               *string  `json:"parent_id"`
	Label                  string   `json:"label"`
	IconKey                string   `json:"icon_key"`
	MenuType               string   `json:"menu_type"`
	RoutePath              *string  `json:"route_path"`
	OpenInNewTab           *bool    `json:"open_in_new_tab"`
	RequiredPermissionCode *string  `json:"required_permission_code"`
	SortOrder              int      `json:"sort_order"`
	IsVisible              *bool    `json:"is_visible"`
	RoleIDs                []string `json:"role_ids"`
}

// UpdateAdminMenuInput holds inputs for PUT /api/admin/menus/{id}.
type UpdateAdminMenuInput struct {
	ParentID               *string   `json:"parent_id"`
	Label                  string    `json:"label"`
	IconKey                string    `json:"icon_key"`
	RoutePath              *string   `json:"route_path"`
	OpenInNewTab           *bool     `json:"open_in_new_tab"`
	RequiredPermissionCode *string   `json:"required_permission_code"`
	SortOrder              *int      `json:"sort_order"`
	IsVisible              *bool     `json:"is_visible"`
	RoleIDs                *[]string `json:"role_ids"`
}

// ReorderMenuItemInput represents one entry in PATCH /api/admin/menus/reorder.
type ReorderMenuItemInput struct {
	ID        string  `json:"id"`
	ParentID  *string `json:"parent_id"`
	SortOrder int     `json:"sort_order"`
}

// MenuService manages flexible sidebar navigation resolution and CMS menu hierarchy configuration.
type MenuService struct {
	repo    MenuRepository
	catalog MenuValidationCatalog
	logger  *slog.Logger
}

// NewMenuService constructs a MenuService.
func NewMenuService(repo MenuRepository, catalog MenuValidationCatalog, logger *slog.Logger) (*MenuService, error) {
	if repo == nil {
		return nil, errors.New("menu service: repository is required")
	}
	if catalog == nil {
		return nil, errors.New("menu service: validation catalog is required")
	}
	return &MenuService{
		repo:    repo,
		catalog: catalog,
		logger:  logger,
	}, nil
}

// GetNavigation resolves the visible 2-level menu tree for the authenticated actor and prunes empty groups.
func (s *MenuService) GetNavigation(ctx context.Context, authCtx AuthContext) ([]AdminNavigationNode, error) {
	menus, err := s.repo.ListAllMenus(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("list visible menus: %w", err)
	}
	rolesMap, err := s.repo.ListMenuRolesMap(ctx)
	if err != nil {
		return nil, fmt.Errorf("list menu role scopes: %w", err)
	}

	userRoleSet := make(map[string]struct{}, len(authCtx.RoleIDs))
	for _, rid := range authCtx.RoleIDs {
		userRoleSet[rid] = struct{}{}
	}

	isCandidate := func(m repository.AdminMenu) bool {
		if authCtx.IsSuperAdmin {
			return true
		}
		if m.RequiredPermissionCode != nil && !authCtx.HasPermission(*m.RequiredPermissionCode) {
			return false
		}
		scopedRoles := rolesMap[m.ID]
		if len(scopedRoles) == 0 {
			return true
		}
		for _, rr := range scopedRoles {
			if _, ok := userRoleSet[rr.ID]; ok {
				return true
			}
		}
		return false
	}

	roots := make([]repository.AdminMenu, 0)
	childrenByParent := make(map[string][]repository.AdminMenu)
	for _, m := range menus {
		if !isCandidate(m) {
			continue
		}
		if m.ParentID == nil {
			roots = append(roots, m)
		} else {
			childrenByParent[*m.ParentID] = append(childrenByParent[*m.ParentID], m)
		}
	}

	sortMenus := func(list []repository.AdminMenu) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].SortOrder != list[j].SortOrder {
				return list[i].SortOrder < list[j].SortOrder
			}
			return list[i].CreatedAt.Before(list[j].CreatedAt)
		})
	}

	sortMenus(roots)

	tree := make([]AdminNavigationNode, 0, len(roots))
	for _, root := range roots {
		rawChildren := childrenByParent[root.ID]
		sortMenus(rawChildren)

		children := make([]AdminNavigationNode, 0, len(rawChildren))
		for _, ch := range rawChildren {
			children = append(children, AdminNavigationNode{
				ID:           ch.ID,
				MenuKey:      ch.MenuKey,
				Label:        ch.Label,
				IconKey:      ch.IconKey,
				MenuType:     ch.MenuType,
				RoutePath:    ch.RoutePath,
				OpenInNewTab: ch.OpenInNewTab,
				SortOrder:    ch.SortOrder,
				Children:     make([]AdminNavigationNode, 0),
			})
		}

		// Prune group headers that have zero visible child nodes for this user.
		if root.MenuType == "group" && len(children) == 0 {
			continue
		}

		tree = append(tree, AdminNavigationNode{
			ID:           root.ID,
			MenuKey:      root.MenuKey,
			Label:        root.Label,
			IconKey:      root.IconKey,
			MenuType:     root.MenuType,
			RoutePath:    root.RoutePath,
			OpenInNewTab: root.OpenInNewTab,
			SortOrder:    root.SortOrder,
			Children:     children,
		})
	}

	return tree, nil
}

// ListMenus returns the full 2-level admin menu configuration tree (including hidden items) and total node count.
func (s *MenuService) ListMenus(ctx context.Context) ([]AdminMenuConfigNode, int, error) {
	menus, err := s.repo.ListAllMenus(ctx, false)
	if err != nil {
		return nil, 0, fmt.Errorf("list all menus: %w", err)
	}
	rolesMap, err := s.repo.ListMenuRolesMap(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("list menu roles: %w", err)
	}

	roots := make([]repository.AdminMenu, 0)
	childrenByParent := make(map[string][]repository.AdminMenu)
	for _, m := range menus {
		if m.ParentID == nil {
			roots = append(roots, m)
		} else {
			childrenByParent[*m.ParentID] = append(childrenByParent[*m.ParentID], m)
		}
	}

	tree := make([]AdminMenuConfigNode, 0, len(roots))
	for _, root := range roots {
		rawChildren := childrenByParent[root.ID]
		children := make([]AdminMenuConfigNode, 0, len(rawChildren))
		for _, ch := range rawChildren {
			children = append(children, toAdminMenuConfigNode(ch, rolesMap[ch.ID], nil))
		}
		tree = append(tree, toAdminMenuConfigNode(root, rolesMap[root.ID], children))
	}

	return tree, len(menus), nil
}

// GetMenu retrieves a single menu node with its attached role refs.
func (s *MenuService) GetMenu(ctx context.Context, id string) (AdminMenuConfigNode, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return AdminMenuConfigNode{}, ErrNotFound
	}
	m, roles, err := s.repo.GetMenuByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return AdminMenuConfigNode{}, ErrNotFound
		}
		return AdminMenuConfigNode{}, fmt.Errorf("get menu: %w", err)
	}
	return toAdminMenuConfigNode(m, roles, nil), nil
}

// CreateMenu creates a custom group, item, or external menu node with depth & integrity validation.
func (s *MenuService) CreateMenu(ctx context.Context, actor AuthContext, clientIP string, input CreateAdminMenuInput) (AdminMenuConfigNode, error) {
	menuKey := strings.ToLower(strings.TrimSpace(input.MenuKey))
	if !menuKeyRegex.MatchString(menuKey) {
		return AdminMenuConfigNode{}, ValidationError{Message: "menu_key must be lowercase snake_case (2-63 chars, starting with a-z)"}
	}

	menuType := strings.ToLower(strings.TrimSpace(input.MenuType))
	if menuType != "group" && menuType != "item" && menuType != "external" {
		return AdminMenuConfigNode{}, ValidationError{Message: "menu_type must be one of: group, item, external"}
	}

	label, iconKey, err := validateMenuLabelAndIcon(input.Label, input.IconKey)
	if err != nil {
		return AdminMenuConfigNode{}, err
	}

	routePath, err := validateMenuRoutePath(menuType, input.RoutePath)
	if err != nil {
		return AdminMenuConfigNode{}, err
	}

	parentID, err := s.validateParentForMenu(ctx, "", menuType, input.ParentID)
	if err != nil {
		return AdminMenuConfigNode{}, err
	}

	permCode, err := s.validateOptionalPermissionCode(ctx, input.RequiredPermissionCode)
	if err != nil {
		return AdminMenuConfigNode{}, err
	}

	roleIDs, err := s.validateRoleIDs(ctx, input.RoleIDs)
	if err != nil {
		return AdminMenuConfigNode{}, err
	}

	openInNewTab := boolOrDefault(input.OpenInNewTab, menuType == "external")
	if menuType == "group" {
		openInNewTab = false
	}

	created, roles, err := s.repo.CreateMenu(ctx, repository.AdminMenu{
		ParentID:               parentID,
		MenuKey:                menuKey,
		Label:                  label,
		IconKey:                iconKey,
		MenuType:               menuType,
		RoutePath:              routePath,
		OpenInNewTab:           openInNewTab,
		RequiredPermissionCode: permCode,
		SortOrder:              input.SortOrder,
		IsVisible:              boolOrDefault(input.IsVisible, true),
	}, roleIDs)
	if err != nil {
		if errors.Is(err, repository.ErrConflict) {
			return AdminMenuConfigNode{}, ConflictError{Message: "menu_key already exists"}
		}
		return AdminMenuConfigNode{}, fmt.Errorf("create admin menu: %w", err)
	}

	s.logAudit(ctx, actor, clientIP, "menu.created", "menu", &created.ID, fmt.Sprintf("created menu %s", created.MenuKey))
	return toAdminMenuConfigNode(created, roles, nil), nil
}

// UpdateMenu modifies a menu node's label, icon, parent, ordering, visibility, or role scopes.
func (s *MenuService) UpdateMenu(ctx context.Context, actor AuthContext, clientIP, id string, input UpdateAdminMenuInput) (AdminMenuConfigNode, error) {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return AdminMenuConfigNode{}, ErrNotFound
	}

	existing, _, err := s.repo.GetMenuByID(ctx, cleanID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return AdminMenuConfigNode{}, ErrNotFound
		}
		return AdminMenuConfigNode{}, fmt.Errorf("get existing menu: %w", err)
	}

	label, iconKey, err := validateMenuLabelAndIcon(input.Label, input.IconKey)
	if err != nil {
		return AdminMenuConfigNode{}, err
	}

	parentID, err := s.validateParentForMenu(ctx, existing.ID, existing.MenuType, input.ParentID)
	if err != nil {
		return AdminMenuConfigNode{}, err
	}

	// Ensure attaching parentID does not push existing children to depth 3.
	if parentID != nil {
		allMenus, err := s.repo.ListAllMenus(ctx, false)
		if err != nil {
			return AdminMenuConfigNode{}, fmt.Errorf("check menu children: %w", err)
		}
		for _, m := range allMenus {
			if m.ParentID != nil && *m.ParentID == existing.ID {
				return AdminMenuConfigNode{}, ValidationError{Message: "a menu with child items cannot be nested under another parent"}
			}
		}
	}

	routePath := existing.RoutePath
	if existing.MenuType == "group" {
		routePath = nil
	} else if !existing.IsSystem && input.RoutePath != nil {
		routePath, err = validateMenuRoutePath(existing.MenuType, input.RoutePath)
		if err != nil {
			return AdminMenuConfigNode{}, err
		}
	}

	permCode := existing.RequiredPermissionCode
	if !existing.IsSystem && input.RequiredPermissionCode != nil {
		permCode, err = s.validateOptionalPermissionCode(ctx, input.RequiredPermissionCode)
		if err != nil {
			return AdminMenuConfigNode{}, err
		}
	}

	sortOrder := existing.SortOrder
	if input.SortOrder != nil {
		sortOrder = *input.SortOrder
	}
	isVisible := boolOrDefault(input.IsVisible, existing.IsVisible)
	openInNewTab := boolOrDefault(input.OpenInNewTab, existing.OpenInNewTab)
	if existing.MenuType == "group" {
		openInNewTab = false
	}

	replaceRoles := input.RoleIDs != nil
	var roleIDs []string
	if replaceRoles {
		roleIDs, err = s.validateRoleIDs(ctx, *input.RoleIDs)
		if err != nil {
			return AdminMenuConfigNode{}, err
		}
	}

	updated, roles, err := s.repo.UpdateMenu(ctx, repository.AdminMenu{
		ID:                     cleanID,
		ParentID:               parentID,
		Label:                  label,
		IconKey:                iconKey,
		RoutePath:              routePath,
		OpenInNewTab:           openInNewTab,
		RequiredPermissionCode: permCode,
		SortOrder:              sortOrder,
		IsVisible:              isVisible,
	}, replaceRoles, roleIDs)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return AdminMenuConfigNode{}, ErrNotFound
		}
		return AdminMenuConfigNode{}, fmt.Errorf("update admin menu: %w", err)
	}

	s.logAudit(ctx, actor, clientIP, "menu.updated", "menu", &updated.ID, fmt.Sprintf("updated menu %s", updated.MenuKey))
	return toAdminMenuConfigNode(updated, roles, nil), nil
}

// ReorderMenus atomically validates hierarchy invariants (max depth 2, no cycles, group root only) and updates menu positions.
func (s *MenuService) ReorderMenus(ctx context.Context, actor AuthContext, clientIP string, inputs []ReorderMenuItemInput) error {
	if len(inputs) == 0 {
		return ValidationError{Message: "items array must not be empty"}
	}

	allMenus, err := s.repo.ListAllMenus(ctx, false)
	if err != nil {
		return fmt.Errorf("load menus for reorder: %w", err)
	}

	byID := make(map[string]repository.AdminMenu, len(allMenus))
	resultingParent := make(map[string]*string, len(allMenus))
	for _, m := range allMenus {
		byID[m.ID] = m
		resultingParent[m.ID] = m.ParentID
	}

	seen := make(map[string]struct{}, len(inputs))
	updates := make([]repository.MenuReorderItem, 0, len(inputs))

	for _, item := range inputs {
		cleanID := strings.TrimSpace(item.ID)
		if !isValidUUID(cleanID) {
			return ValidationError{Message: "each menu item id must be a valid UUID"}
		}
		if _, dup := seen[cleanID]; dup {
			return ValidationError{Message: "duplicate menu id in reorder payload"}
		}
		seen[cleanID] = struct{}{}

		menuRow, ok := byID[cleanID]
		if !ok {
			return ErrNotFound
		}

		var parentPtr *string
		if item.ParentID != nil && strings.TrimSpace(*item.ParentID) != "" {
			cleanParent := strings.TrimSpace(*item.ParentID)
			if !isValidUUID(cleanParent) {
				return ValidationError{Message: "parent_id must be a valid UUID"}
			}
			if cleanParent == cleanID {
				return ValidationError{Message: "menu cannot be its own parent"}
			}
			if menuRow.MenuType == "group" {
				return ValidationError{Message: "group menu must stay at root level (parent_id must be null)"}
			}
			if _, parentExists := byID[cleanParent]; !parentExists {
				return ValidationError{Message: "parent_id does not exist"}
			}
			parentPtr = &cleanParent
		}

		resultingParent[cleanID] = parentPtr
		updates = append(updates, repository.MenuReorderItem{
			ID:        cleanID,
			ParentID:  parentPtr,
			SortOrder: item.SortOrder,
		})
	}

	// Enforce max depth 2 & cycle freedom across the resulting state.
	for id, parentPtr := range resultingParent {
		if parentPtr == nil {
			continue
		}
		if *parentPtr == id {
			return ValidationError{Message: "menu cycle detected"}
		}
		if resultingParent[*parentPtr] != nil {
			return ValidationError{Message: "menu hierarchy cannot exceed 2 levels or contain cycles"}
		}
	}

	if err := s.repo.ReorderMenus(ctx, updates); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("reorder menus: %w", err)
	}

	s.logAudit(ctx, actor, clientIP, "menu.reordered", "menu", nil, fmt.Sprintf("reordered %d menu items", len(updates)))
	return nil
}

// DeleteMenu removes a non-system custom menu node.
func (s *MenuService) DeleteMenu(ctx context.Context, actor AuthContext, clientIP, id string) error {
	cleanID := strings.TrimSpace(id)
	if !isValidUUID(cleanID) {
		return ErrNotFound
	}

	if err := s.repo.DeleteMenu(ctx, cleanID); err != nil {
		switch {
		case errors.Is(err, repository.ErrNotFound):
			return ErrNotFound
		case errors.Is(err, repository.ErrSystemMenuProtected):
			return ConflictError{Message: "system menu cannot be deleted"}
		default:
			return fmt.Errorf("delete menu: %w", err)
		}
	}

	s.logAudit(ctx, actor, clientIP, "menu.deleted", "menu", &cleanID, fmt.Sprintf("deleted custom menu %s", cleanID))
	return nil
}

// ResetDefaults restores default label, icon, ordering, parent layout, and visibility for all system menus.
func (s *MenuService) ResetDefaults(ctx context.Context, actor AuthContext, clientIP string) ([]AdminMenuConfigNode, error) {
	if err := s.repo.ResetSystemMenuDefaults(ctx); err != nil {
		return nil, fmt.Errorf("reset system menu defaults: %w", err)
	}
	s.logAudit(ctx, actor, clientIP, "menu.reset_defaults", "menu", nil, "restored system menu defaults")

	tree, _, err := s.ListMenus(ctx)
	if err != nil {
		return nil, err
	}
	return tree, nil
}

func (s *MenuService) validateParentForMenu(ctx context.Context, selfID, menuType string, rawParent *string) (*string, error) {
	if rawParent == nil || strings.TrimSpace(*rawParent) == "" {
		return nil, nil
	}
	cleanParent := strings.TrimSpace(*rawParent)
	if !isValidUUID(cleanParent) {
		return nil, ValidationError{Message: "parent_id must be a valid UUID"}
	}
	if menuType == "group" {
		return nil, ValidationError{Message: "group menu must be at root level (parent_id must be null)"}
	}
	if selfID != "" && cleanParent == selfID {
		return nil, ValidationError{Message: "menu cannot be its own parent"}
	}

	parent, _, err := s.repo.GetMenuByID(ctx, cleanParent)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ValidationError{Message: "parent menu does not exist"}
		}
		return nil, fmt.Errorf("load parent menu: %w", err)
	}
	if parent.ParentID != nil {
		return nil, ValidationError{Message: "parent menu cannot itself be a child item (max depth is 2)"}
	}
	return &cleanParent, nil
}

func (s *MenuService) validateOptionalPermissionCode(ctx context.Context, raw *string) (*string, error) {
	clean, err := normalizeOptionalString(raw, 100, "required_permission_code")
	if err != nil || clean == nil {
		return clean, err
	}
	exists, err := s.catalog.PermissionCodeExists(ctx, *clean)
	if err != nil {
		return nil, fmt.Errorf("check required_permission_code: %w", err)
	}
	if !exists {
		return nil, ValidationError{Message: fmt.Sprintf("unknown required_permission_code: %s", *clean)}
	}
	return clean, nil
}

func (s *MenuService) validateRoleIDs(ctx context.Context, rawIDs []string) ([]string, error) {
	cleanIDs := dedupeNonEmptyStrings(rawIDs)
	for _, rid := range cleanIDs {
		if !isValidUUID(rid) {
			return nil, ValidationError{Message: "role_ids must contain valid UUIDs"}
		}
	}
	if len(cleanIDs) == 0 {
		return make([]string, 0), nil
	}
	roles, err := s.catalog.ValidateRoleIDsExist(ctx, cleanIDs)
	if err != nil {
		return nil, fmt.Errorf("validate menu role_ids: %w", err)
	}
	if len(roles) != len(cleanIDs) {
		return nil, ValidationError{Message: "one or more role_ids do not exist"}
	}
	return cleanIDs, nil
}

func (s *MenuService) logAudit(ctx context.Context, actor AuthContext, clientIP, action, targetType string, targetID *string, summary string) {
	var actorID *string
	if isValidUUID(actor.UserID) {
		id := actor.UserID
		actorID = &id
	}
	var ipPtr *string
	if cleanIP := strings.TrimSpace(clientIP); cleanIP != "" && cleanIP != "unknown" {
		if len(cleanIP) > 64 {
			cleanIP = cleanIP[:64]
		}
		ipPtr = &cleanIP
	}
	if err := s.catalog.CreateAuditLog(ctx, repository.AuditLogEntry{
		ActorUserID: actorID,
		ActorName:   actor.ActorDisplayName(),
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID,
		Summary:     summary,
		IPAddress:   ipPtr,
	}); err != nil && s.logger != nil {
		s.logger.WarnContext(ctx, "failed to record menu audit log", "action", action, "error", err)
	}
}

func validateMenuLabelAndIcon(rawLabel, rawIcon string) (string, string, error) {
	label := strings.TrimSpace(rawLabel)
	if label == "" || len(label) > 100 {
		return "", "", ValidationError{Message: "label is required and must not exceed 100 characters"}
	}
	iconKey := strings.ToLower(strings.TrimSpace(rawIcon))
	if _, ok := allowedMenuIcons[iconKey]; !ok {
		return "", "", ValidationError{Message: "icon_key is not in the allowed icon whitelist"}
	}
	return label, iconKey, nil
}

func validateMenuRoutePath(menuType string, raw *string) (*string, error) {
	if menuType == "group" {
		if raw != nil && strings.TrimSpace(*raw) != "" {
			return nil, ValidationError{Message: "route_path must be null for group menus"}
		}
		return nil, nil
	}

	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, ValidationError{Message: "route_path is required for item and external menus"}
	}
	clean := strings.TrimSpace(*raw)
	if len(clean) > 255 {
		return nil, ValidationError{Message: "route_path must not exceed 255 characters"}
	}
	if strings.ContainsAny(clean, " \t\r\n") {
		return nil, ValidationError{Message: "route_path must not contain whitespace"}
	}

	if menuType == "item" {
		if !strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "//") {
			return nil, ValidationError{Message: "route_path for internal menu items must start with '/'"}
		}
		return &clean, nil
	}

	parsed, err := url.Parse(clean)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, ValidationError{Message: "route_path for external menus must be a valid http or https URL"}
	}
	return &clean, nil
}

func toAdminMenuConfigNode(m repository.AdminMenu, roles []repository.AdminMenuRoleRef, children []AdminMenuConfigNode) AdminMenuConfigNode {
	if roles == nil {
		roles = make([]repository.AdminMenuRoleRef, 0)
	}
	if children == nil {
		children = make([]AdminMenuConfigNode, 0)
	}
	return AdminMenuConfigNode{
		ID:                     m.ID,
		ParentID:               m.ParentID,
		MenuKey:                m.MenuKey,
		Label:                  m.Label,
		IconKey:                m.IconKey,
		MenuType:               m.MenuType,
		RoutePath:              m.RoutePath,
		OpenInNewTab:           m.OpenInNewTab,
		RequiredPermissionCode: m.RequiredPermissionCode,
		SortOrder:              m.SortOrder,
		IsVisible:              m.IsVisible,
		IsSystem:               m.IsSystem,
		Roles:                  roles,
		Children:               children,
		CreatedAt:              m.CreatedAt,
		UpdatedAt:              m.UpdatedAt,
	}
}
