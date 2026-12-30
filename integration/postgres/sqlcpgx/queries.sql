-- name: InsertCompany :one
INSERT INTO companies (name)
VALUES ($1)
RETURNING *;

-- name: DeleteCompany :exec
DELETE FROM companies WHERE id = $1;

-- name: InsertUser :one
INSERT INTO users (company_id, name)
VALUES ($1, $2)
RETURNING *;

-- name: DeleteUser :exec
DELETE FROM users WHERE id = $1;

-- name: InsertProject :one
INSERT INTO projects (company_id, name)
VALUES ($1, $2)
RETURNING *;

-- name: DeleteProject :exec
DELETE FROM projects WHERE id = $1;

-- name: InsertTask :one
INSERT INTO tasks (project_id, assignee_user_id, title, status)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: DeleteTask :exec
DELETE FROM tasks WHERE id = $1;

-- name: InsertDepartment :one
INSERT INTO departments (name)
VALUES ($1)
RETURNING *;

-- name: DeleteDepartment :exec
DELETE FROM departments WHERE id = $1;

-- name: InsertEmployee :one
INSERT INTO employees (department_id, name)
VALUES ($1, $2)
RETURNING *;

-- name: DeleteEmployee :exec
DELETE FROM employees WHERE id = $1;

-- name: InsertRegion :one
INSERT INTO regions (code, number, name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: DeleteRegion :exec
DELETE FROM regions WHERE code = $1 AND number = $2;

-- name: InsertDeployment :one
INSERT INTO deployments (region_code, region_number, name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: DeleteDeployment :exec
DELETE FROM deployments WHERE id = $1;

-- name: InsertArticle :one
INSERT INTO articles (title)
VALUES ($1)
RETURNING *;

-- name: DeleteArticle :exec
DELETE FROM articles WHERE id = $1;

-- name: InsertTag :one
INSERT INTO tags (name)
VALUES ($1)
RETURNING *;

-- name: DeleteTag :exec
DELETE FROM tags WHERE id = $1;

-- name: InsertArticleTag :one
INSERT INTO article_tags (article_id, tag_id)
VALUES ($1, $2)
RETURNING *;

-- name: DeleteArticleTag :exec
DELETE FROM article_tags WHERE article_id = $1 AND tag_id = $2;

-- name: InsertTeam :one
INSERT INTO teams (id, name)
VALUES ($1, $2)
RETURNING *;

-- name: DeleteTeam :exec
DELETE FROM teams WHERE id = $1;

-- name: InsertMember :one
INSERT INTO members (id, team_id, name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: DeleteMember :exec
DELETE FROM members WHERE id = $1;

-- name: InsertBadge :one
INSERT INTO badges (id, member_id, label)
VALUES ($1, $2, $3)
RETURNING *;

-- name: DeleteBadge :exec
DELETE FROM badges WHERE id = $1;
