-- Central outbox for cross-module events. See
-- irovee/CONTRACT-CLARIFICATIONS.md section 4 (outbox column spec).
-- No scoping column: overlays, if any, live outside OSS.
CREATE TABLE IF NOT EXISTS base.outbox (
  id               uuid PRIMARY KEY,
  schema           text NOT NULL,
  aggregate        text NOT NULL,
  type             text NOT NULL,
  payload          jsonb NOT NULL,
  idempotency_key  text NOT NULL UNIQUE,
  status           text NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending','claimed','done','failed')),
  created_at       timestamptz NOT NULL DEFAULT now(),
  claimed_at       timestamptz NULL
);

CREATE INDEX IF NOT EXISTS idx_base_outbox_dispatch
  ON base.outbox (status, created_at);
CREATE INDEX IF NOT EXISTS idx_base_outbox_type
  ON base.outbox (type, status);
