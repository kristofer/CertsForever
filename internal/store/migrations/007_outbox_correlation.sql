-- 007_outbox_correlation.sql — each queued email remembers the request that
-- queued it, so the worker's log lines and spans join that request's trace.
-- Both are empty for email queued outside a request (CLI, reminders).
ALTER TABLE email_outbox ADD COLUMN request_id TEXT NOT NULL DEFAULT '';
ALTER TABLE email_outbox ADD COLUMN traceparent TEXT NOT NULL DEFAULT '';
