// Package config provides strict, typed configuration loading helpers for
// production services.
//
// Responsibilities:
//   - Declare required and optional configuration fields.
//   - Parse values into stable typed representations.
//   - Produce reports that CI and bootstrap code can inspect without panics.
//
// AI-MAINTENANCE-NOTE:
// Keep parsing strict. Do not add fallback key guessing or silent coercion for
// production configuration because that hides deployment drift.
package baseconfig
