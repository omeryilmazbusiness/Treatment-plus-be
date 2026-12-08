-- Clinic staff role. ADD VALUE cannot be used in the same transaction as DDL/DML using it, so it lives alone.
ALTER TYPE identity_role ADD VALUE IF NOT EXISTS 'staff';
