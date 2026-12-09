package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrSystemMenuProtected indicates a system menu cannot be deleted.
var ErrSystemMenuProtected = errors.New("system menu cannot be deleted")

// AdminMenuRoleRef identifies a role attached to an admin_menu visibility scope.
type AdminMenuRoleRef struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// AdminMenu represents a row in the admin_menus table.
type AdminMenu struct {
	ID                     string
	ParentID               *string
	MenuKey                string
	Label                  string
	IconKey                string
	MenuType               string
	RoutePath              *string
	OpenInNewTab           bool
	RequiredPermissionCode *string
	SortOrder              int
	IsVisible              bool
	IsSystem               bool
	DefaultLabel           *string
	DefaultIconKey         *string
	DefaultSortOrder       *int
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// MenuReorderItem carries one node's updated parent_id and sort_order in a batch reorder transaction.
type MenuReorderItem struct {
	ID        string
	ParentID  *string
	SortOrder int
}

const adminMenuSelectColumns = `
	id::text, parent_id::text, menu_key, label, icon_key, menu_type, route_path,
	open_in_new_tab, required_permission_code, sort_order, is_visible, is_system,
	default_label, default_icon_key, default_sort_order, created_at, updated_at
`

// MenuRepository performs parameterized SQL operations on admin_menus and menu_roles.
type MenuRepository struct {
	pool *pgxpool.Pool
}

// NewMenuRepository constructs a MenuRepository backed by a pgxpool.Pool.
func NewMenuRepository(pool *pgxpool.Pool) *MenuRepository {
	return &MenuRepository{pool: pool}
}

func scanAdminMenu(scanner interface{ Scan(dest ...any) error }) (AdminMenu, error) {
	var m AdminMenu
	err := scanner.Scan(
		&m.ID,
		&m.ParentID,
		&m.MenuKey,
		&m.Label,
		&m.IconKey,
		&m.MenuType,
		&m.RoutePath,
		&m.OpenInNewTab,
		&m.RequiredPermissionCode,
		&m.SortOrder,
		&m.IsVisible,
		&m.IsSystem,
		&m.DefaultLabel,
		&m.DefaultIconKey,
		&m.DefaultSortOrder,
		&m.CreatedAt,
		&m.UpdatedAt,
	)
	return m, err
}

// ListAllMenus returns all menus (or visible-only menus) ordered by sort_order and created_at.
func (r *MenuRepository) ListAllMenus(ctx context.Context, visibleOnly bool) ([]AdminMenu, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM admin_menus
		WHERE ($1::boolean = FALSE OR is_visible = TRUE)
		ORDER BY sort_order ASC, created_at ASC
	`, adminMenuSelectColumns)

	rows, err := r.pool.Query(ctx, query, visibleOnly)
	if err != nil {
		return nil, fmt.Errorf("list admin menus: %w", err)
	}
	defer rows.Close()

	menus := make([]AdminMenu, 0)
	for rows.Next() {
		m, err := scanAdminMenu(rows)
		if err != nil {
			return nil, fmt.Errorf("scan admin menu: %w", err)
		}
		menus = append(menus, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate admin menus: %w", err)
	}
	return menus, nil
}

// ListMenuRolesMap returns all menu_roles entries grouped by menu_id.
func (r *MenuRepository) ListMenuRolesMap(ctx context.Context) (map[string][]AdminMenuRoleRef, error) {
	const query = `
		SELECT mr.menu_id::text, r.id::text, r.code, r.name
		FROM menu_roles mr
		JOIN roles r ON r.id = mr.role_id
		ORDER BY r.is_system DESC, r.code ASC
	`
	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list menu roles: %w", err)
	}
	defer rows.Close()

	grouped := make(map[string][]AdminMenuRoleRef)
	for rows.Next() {
		var menuID string
		var ref AdminMenuRoleRef
		if err := rows.Scan(&menuID, &ref.ID, &ref.Code, &ref.Name); err != nil {
			return nil, fmt.Errorf("scan menu role ref: %w", err)
		}
		grouped[menuID] = append(grouped[menuID], ref)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate menu roles: %w", err)
	}
	return grouped, nil
}

// GetMenuByID retrieves a single admin_menus row and its attached role refs.
func (r *MenuRepository) GetMenuByID(ctx context.Context, id string) (AdminMenu, []AdminMenuRoleRef, error) {
	query := fmt.Sprintf(`
		SELECT %s
		FROM admin_menus
		WHERE id = $1::uuid
	`, adminMenuSelectColumns)

	m, err := scanAdminMenu(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AdminMenu{}, nil, ErrNotFound
		}
		return AdminMenu{}, nil, fmt.Errorf("get admin menu by id: %w", err)
	}

	const rolesQuery = `
		SELECT r.id::text, r.code, r.name
		FROM menu_roles mr
		JOIN roles r ON r.id = mr.role_id
		WHERE mr.menu_id = $1::uuid
		ORDER BY r.is_system DESC, r.code ASC
	`
	rows, err := r.pool.Query(ctx, rolesQuery, id)
	if err != nil {
		return AdminMenu{}, nil, fmt.Errorf("list single menu roles: %w", err)
	}
	defer rows.Close()

	refs := make([]AdminMenuRoleRef, 0)
	for rows.Next() {
		var ref AdminMenuRoleRef
		if err := rows.Scan(&ref.ID, &ref.Code, &ref.Name); err != nil {
			return AdminMenu{}, nil, fmt.Errorf("scan single menu role: %w", err)
		}
		refs = append(refs, ref)
	}
	if err := rows.Err(); err != nil {
		return AdminMenu{}, nil, fmt.Errorf("iterate single menu roles: %w", err)
	}
	return m, refs, nil
}

// CreateMenu inserts a custom menu node and its optional menu_roles inside a transaction.
func (r *MenuRepository) CreateMenu(ctx context.Context, m AdminMenu, roleIDs []string) (AdminMenu, []AdminMenuRoleRef, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AdminMenu{}, nil, fmt.Errorf("begin create menu tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const insertQuery = `
		INSERT INTO admin_menus (
			parent_id, menu_key, label, icon_key, menu_type, route_path,
			open_in_new_tab, required_permission_code, sort_order, is_visible, is_system
		)
		VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, FALSE)
		RETURNING id::text
	`
	var menuID string
	if err := tx.QueryRow(
		ctx,
		insertQuery,
		m.ParentID,
		m.MenuKey,
		m.Label,
		m.IconKey,
		m.MenuType,
		m.RoutePath,
		m.OpenInNewTab,
		m.RequiredPermissionCode,
		m.SortOrder,
		m.IsVisible,
	).Scan(&menuID); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return AdminMenu{}, nil, ErrConflict
		}
		return AdminMenu{}, nil, fmt.Errorf("insert admin menu: %w", err)
	}

	if err := replaceMenuRolesTx(ctx, tx, menuID, roleIDs); err != nil {
		return AdminMenu{}, nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return AdminMenu{}, nil, fmt.Errorf("commit create menu tx: %w", err)
	}

	return r.GetMenuByID(ctx, menuID)
}

// UpdateMenu modifies a menu node and optionally replaces its menu_roles atomically.
func (r *MenuRepository) UpdateMenu(ctx context.Context, m AdminMenu, replaceRoles bool, roleIDs []string) (AdminMenu, []AdminMenuRoleRef, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AdminMenu{}, nil, fmt.Errorf("begin update menu tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const updateQuery = `
		UPDATE admin_menus
		SET parent_id = $2::uuid,
		    label = $3,
		    icon_key = $4,
		    route_path = $5,
		    open_in_new_tab = $6,
		    required_permission_code = $7,
		    sort_order = $8,
		    is_visible = $9
		WHERE id = $1::uuid
		RETURNING id::text
	`
	var updatedID string
	if err := tx.QueryRow(
		ctx,
		updateQuery,
		m.ID,
		m.ParentID,
		m.Label,
		m.IconKey,
		m.RoutePath,
		m.OpenInNewTab,
		m.RequiredPermissionCode,
		m.SortOrder,
		m.IsVisible,
	).Scan(&updatedID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AdminMenu{}, nil, ErrNotFound
		}
		return AdminMenu{}, nil, fmt.Errorf("update admin menu: %w", err)
	}

	if replaceRoles {
		if err := replaceMenuRolesTx(ctx, tx, updatedID, roleIDs); err != nil {
			return AdminMenu{}, nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return AdminMenu{}, nil, fmt.Errorf("commit update menu tx: %w", err)
	}

	return r.GetMenuByID(ctx, updatedID)
}

// ReorderMenus updates parent_id and sort_order for multiple menu nodes in a single transaction.
func (r *MenuRepository) ReorderMenus(ctx context.Context, items []MenuReorderItem) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin reorder menus tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const query = `
		UPDATE admin_menus
		SET parent_id = $2::uuid,
		    sort_order = $3
		WHERE id = $1::uuid
	`
	for _, item := range items {
		tag, err := tx.Exec(ctx, query, item.ID, item.ParentID, item.SortOrder)
		if err != nil {
			return fmt.Errorf("update menu order: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit reorder menus tx: %w", err)
	}
	return nil
}

// DeleteMenu deletes a custom menu (is_system = FALSE).
func (r *MenuRepository) DeleteMenu(ctx context.Context, id string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete menu tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var isSystem bool
	if err := tx.QueryRow(ctx, `SELECT is_system FROM admin_menus WHERE id = $1::uuid FOR UPDATE`, id).Scan(&isSystem); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("lock admin menu for delete: %w", err)
	}
	if isSystem {
		return ErrSystemMenuProtected
	}

	if _, err := tx.Exec(ctx, `DELETE FROM admin_menus WHERE id = $1::uuid`, id); err != nil {
		return fmt.Errorf("delete admin menu: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete menu tx: %w", err)
	}
	return nil
}

// ResetSystemMenuDefaults restores default label, icon_key, sort_order, visibility, default parents, and clears role overrides for all system menus.
func (r *MenuRepository) ResetSystemMenuDefaults(ctx context.Context) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin reset system menus tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const restoreFields = `
		UPDATE admin_menus
		SET label = COALESCE(default_label, label),
		    icon_key = COALESCE(default_icon_key, icon_key),
		    sort_order = COALESCE(default_sort_order, sort_order),
		    is_visible = TRUE
		WHERE is_system = TRUE
	`
	if _, err := tx.Exec(ctx, restoreFields); err != nil {
		return fmt.Errorf("restore system menu fields: %w", err)
	}

	const resetRootParents = `
		UPDATE admin_menus
		SET parent_id = NULL
		WHERE is_system = TRUE
		  AND menu_key IN ('dashboard', 'profile', 'services', 'advantages', 'gears', 'workflows', 'projects', 'share_links', 'access_control')
	`
	if _, err := tx.Exec(ctx, resetRootParents); err != nil {
		return fmt.Errorf("restore system root parents: %w", err)
	}

	const resetChildParents = `
		UPDATE admin_menus AS child
		SET parent_id = grp.id
		FROM admin_menus AS grp
		WHERE grp.menu_key = 'access_control'
		  AND child.is_system = TRUE
		  AND child.menu_key IN ('rbac_users', 'rbac_roles', 'rbac_menus')
	`
	if _, err := tx.Exec(ctx, resetChildParents); err != nil {
		return fmt.Errorf("restore system child parents: %w", err)
	}

	const clearRoleScopes = `
		DELETE FROM menu_roles mr
		USING admin_menus m
		WHERE mr.menu_id = m.id
		  AND m.is_system = TRUE
	`
	if _, err := tx.Exec(ctx, clearRoleScopes); err != nil {
		return fmt.Errorf("clear system menu roles: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit reset system menus tx: %w", err)
	}
	return nil
}

func replaceMenuRolesTx(ctx context.Context, tx pgx.Tx, menuID string, roleIDs []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM menu_roles WHERE menu_id = $1::uuid`, menuID); err != nil {
		return fmt.Errorf("clear menu roles: %w", err)
	}
	if len(roleIDs) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, roleID := range roleIDs {
		batch.Queue(`INSERT INTO menu_roles (menu_id, role_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`, menuID, roleID)
	}
	br := tx.SendBatch(ctx, batch)
	if err := br.Close(); err != nil {
		return fmt.Errorf("insert menu roles: %w", err)
	}
	return nil
}
