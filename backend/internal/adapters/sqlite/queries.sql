-- name: InsertJob :exec
INSERT INTO jobs (id, state, snapshot) VALUES (?, 'queued', ?);

-- name: UpdateJob :exec
UPDATE jobs SET state = ?, snapshot = ?, finished_at = ? WHERE id = ?;

-- name: InterruptRunningJobs :exec
UPDATE jobs SET state = 'interrupted', finished_at = ? WHERE state = 'running';

-- name: QueuedJobs :many
SELECT * FROM jobs WHERE state = 'queued' ORDER BY seq;

-- name: RecentJobs :many
SELECT * FROM jobs
WHERE state NOT IN ('queued', 'running') AND seq <= ?
ORDER BY seq DESC LIMIT 21;

-- name: LatestJob :one
SELECT * FROM jobs ORDER BY seq DESC LIMIT 1;
