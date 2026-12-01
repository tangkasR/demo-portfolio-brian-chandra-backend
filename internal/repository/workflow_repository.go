package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WorkflowStep represents a row in the workflows table.
type WorkflowStep struct {
	ID          string    `json:"id"`
	StepNumber  int       `json:"step_number"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// WorkflowRepository performs parameterized SQL operations on workflows.
type WorkflowRepository struct {
	pool *pgxpool.Pool
}

// NewWorkflowRepository constructs a WorkflowRepository backed by a pgxpool.Pool.
func NewWorkflowRepository(pool *pgxpool.Pool) *WorkflowRepository {
	return &WorkflowRepository{pool: pool}
}

func scanWorkflowStep(scanner interface{ Scan(dest ...any) error }) (WorkflowStep, error) {
	var w WorkflowStep
	err := scanner.Scan(
		&w.ID,
		&w.StepNumber,
		&w.Title,
		&w.Description,
		&w.CreatedAt,
		&w.UpdatedAt,
	)
	return w, err
}

// List returns paginated workflow steps ordered by step_number ASC.
func (r *WorkflowRepository) List(ctx context.Context, limit, offset int) ([]WorkflowStep, int, error) {
	const countQuery = `SELECT COUNT(*) FROM workflows`

	var total int
	if err := r.pool.QueryRow(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count workflows: %w", err)
	}

	const listQuery = `
		SELECT id::text, step_number, title, description, created_at, updated_at
		FROM workflows
		ORDER BY step_number ASC, created_at ASC
		LIMIT $1 OFFSET $2
	`

	rows, err := r.pool.Query(ctx, listQuery, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list workflows: %w", err)
	}
	defer rows.Close()

	items := make([]WorkflowStep, 0)
	for rows.Next() {
		w, err := scanWorkflowStep(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan workflow step: %w", err)
		}
		items = append(items, w)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate workflows: %w", err)
	}

	return items, total, nil
}

// Create inserts a new workflow step row.
func (r *WorkflowRepository) Create(ctx context.Context, w WorkflowStep) (WorkflowStep, error) {
	const query = `
		INSERT INTO workflows (step_number, title, description)
		VALUES ($1, $2, $3)
		RETURNING id::text, step_number, title, description, created_at, updated_at
	`

	created, err := scanWorkflowStep(r.pool.QueryRow(ctx, query, w.StepNumber, w.Title, w.Description))
	if err != nil {
		return WorkflowStep{}, fmt.Errorf("create workflow step: %w", err)
	}

	return created, nil
}

// Update modifies an existing workflow step row by UUID.
func (r *WorkflowRepository) Update(ctx context.Context, w WorkflowStep) (WorkflowStep, error) {
	const query = `
		UPDATE workflows
		SET step_number = $2,
		    title = $3,
		    description = $4
		WHERE id = $1::uuid
		RETURNING id::text, step_number, title, description, created_at, updated_at
	`

	updated, err := scanWorkflowStep(r.pool.QueryRow(ctx, query, w.ID, w.StepNumber, w.Title, w.Description))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return WorkflowStep{}, ErrNotFound
		}
		return WorkflowStep{}, fmt.Errorf("update workflow step: %w", err)
	}

	return updated, nil
}

// Delete removes a workflow step row by UUID.
func (r *WorkflowRepository) Delete(ctx context.Context, id string) error {
	const query = `DELETE FROM workflows WHERE id = $1::uuid`

	tag, err := r.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("delete workflow step: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}
