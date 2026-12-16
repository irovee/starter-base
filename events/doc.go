// Package events defines the provider-neutral async event contract used by
// backend modules.
//
// Modules should depend on this package only. Provider adapters such as
// events/aws are selected in bootstrap code and must not leak into business
// packages.
package events
