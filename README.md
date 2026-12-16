# starter-base (staging)

Future remote: `github.com/irovee/starter-base` — public, Apache-2.0.

Framework: coordinator (`coord/`), resource definitions + generator
(`resource/`), plain CRUD repositories (`store/`), prefix router
(`web/`), in-process scheduler (`sched/`), OSS staticcheck (`lint/`).

Zero tenant symbols. Imports nothing internal.

## Layout

- `coord/` — `Begin/Emit/Commit`, relay modes (`inline-joint`
  default), event registry, saga validation, joint-pair registry.
- `resource/` — tenant-free definitions + dual-profile generator.
- `store/` — plain CRUD, no scoping.
- `web/` — `/{module}/v1/` prefix router, no tenant guards.
- `sched/` — in-process scheduler + `inline-cron` dispatch.
- `lint/` — OSS rules: `tenant` forbidden, cross-schema refs
  forbidden, unregistered events forbidden.

## Status

Staging inside the monorepo. Proved here, then
`git subtree split` into its remote. See `irovee/` contracts.
