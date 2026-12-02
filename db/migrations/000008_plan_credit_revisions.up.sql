-- Track free post-lock revisions (3 edits or 3 days per charged credit) on tp_plans.
ALTER TABLE tp_plans
    ADD COLUMN IF NOT EXISTS free_edits_used integer NOT NULL DEFAULT 0;
