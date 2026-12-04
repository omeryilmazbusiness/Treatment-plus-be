-- Back-office role. ADD VALUE cannot be used in the same transaction, so it lives alone.
ALTER TYPE identity_role ADD VALUE IF NOT EXISTS 'admin';

