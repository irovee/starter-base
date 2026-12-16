// Package production composes base runtime validators into a single boot-time
// readiness gate.
//
// Architecture role:
//   - Aggregates validation for HTTP production config, metadata, query limits,
//     migrations, repository specs, and service-supplied checks.
//   - Exposes opt-in validation that services can run in CI, release jobs, or
//     controlled bootstrap paths.
//
// Restrictions:
//   - Do not wire these checks into root service startup by default. Some checks
//     can perform file, database, or module scans and may slow startup.
//   - Product modules own dependency-specific readiness checks.
package production
