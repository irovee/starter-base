# EAV Model (Per-Entity Value Tables)

This project uses a split EAV model:

- **Master Data module** defines versioned forms, sections, and fields:
  - `metadata_eav_forms`
  - `metadata_eav_sections`
  - `metadata_eav_fields`
- **Each EAVable entity** owns its value tables:
  - `<entity>_number_values`
  - `<entity>_string_values`
  - `<entity>_date_values`
  - `<entity>_boolean_values`
  - `<entity>_string_set_values`

There is **no global `eav_entities` table** in this design.

## Structure Tables (Metadata)

These tables define the published form schema and attributes. Draft definitions
remain isolated until publication.

- `eav_entity_types`: the "kind" of entity (e.g., `user_profile`, `kyc_record`).
- `eav_attributes`: the typed attributes for each entity type.

Storage is derived from the configured control instead of being selected by an
administrator. Scalar controls use `string`, `number`, `date`/`datetime`, or
`boolean` value tables. Datetime values use the date value table and must be
RFC3339. Select and relation controls use string storage. Multiselect controls
use the string-set value table, with one row per selected value. Arbitrary JSON
EAV storage is not supported.

## Per-Entity Value Tables

For any entity that is marked EAVable, create four typed tables that follow the
same ownership and uniqueness shape.

### Example: `users`

Number values table:

```sql
CREATE TABLE IF NOT EXISTS users_number_values (
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by VARCHAR(64),
    updated_by VARCHAR(64),
    id VARCHAR(36) PRIMARY KEY,
    tenant_id VARCHAR(36) NOT NULL,
    entity_id VARCHAR(36) NOT NULL,
    attribute_code VARCHAR(120) NOT NULL,
    value DOUBLE PRECISION NOT NULL,
    CONSTRAINT fk_users_number_values_user FOREIGN KEY (entity_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_users_number_values_tenant_id ON users_number_values (tenant_id);
CREATE INDEX IF NOT EXISTS idx_users_number_values_entity_id ON users_number_values (entity_id);
CREATE INDEX IF NOT EXISTS idx_users_number_values_attribute_code ON users_number_values (attribute_code);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_number_values_entity_attr ON users_number_values (tenant_id, entity_id, attribute_code);
```

String values table:

```sql
CREATE TABLE IF NOT EXISTS users_string_values (
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by VARCHAR(64),
    updated_by VARCHAR(64),
    id VARCHAR(36) PRIMARY KEY,
    tenant_id VARCHAR(36) NOT NULL,
    entity_id VARCHAR(36) NOT NULL,
    attribute_code VARCHAR(120) NOT NULL,
    value VARCHAR(4000) NOT NULL,
    CONSTRAINT fk_users_string_values_user FOREIGN KEY (entity_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_users_string_values_tenant_id ON users_string_values (tenant_id);
CREATE INDEX IF NOT EXISTS idx_users_string_values_entity_id ON users_string_values (entity_id);
CREATE INDEX IF NOT EXISTS idx_users_string_values_attribute_code ON users_string_values (attribute_code);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_string_values_entity_attr ON users_string_values (tenant_id, entity_id, attribute_code);
```

Date values table:

```sql
CREATE TABLE IF NOT EXISTS users_date_values (
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by VARCHAR(64),
    updated_by VARCHAR(64),
    id VARCHAR(36) PRIMARY KEY,
    tenant_id VARCHAR(36) NOT NULL,
    entity_id VARCHAR(36) NOT NULL,
    attribute_code VARCHAR(120) NOT NULL,
    value VARCHAR(80) NOT NULL,
    CONSTRAINT fk_users_date_values_user FOREIGN KEY (entity_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_users_date_values_tenant_id ON users_date_values (tenant_id);
CREATE INDEX IF NOT EXISTS idx_users_date_values_entity_id ON users_date_values (entity_id);
CREATE INDEX IF NOT EXISTS idx_users_date_values_attribute_code ON users_date_values (attribute_code);
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_date_values_entity_attr ON users_date_values (tenant_id, entity_id, attribute_code);
```

## How the pieces fit together

1. Create and publish a form definition in Metadata, for example `user_profile`.
2. Define its fields in Metadata, for example:
   - `preferred_language` (string)
   - `risk_score` (number)
   - `kyc_completed_at` (date)
   - `marketing_opt_in` (boolean)
   - `product_interests` (json)
3. Store the values in the EAVable entity's value tables:
   - `users_string_values` for `preferred_language`
   - `users_number_values` for `risk_score`
   - `users_date_values` for `kyc_completed_at`
   - `users_boolean_values` for `marketing_opt_in`
   - `users_string_set_values` for `product_interests`, one selected value per row

## Base helpers

The base module provides two small helpers:

- `eav.EAVable` interface to mark an entity as EAVable.
- `eav.ValueTableNames(entityName)` to compute the three table names.
