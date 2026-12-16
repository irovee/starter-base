package base

import "github.com/irovee/starter-base/buildercapability"

// BuilderCapabilities returns a deterministic snapshot of every capability
// published by registered modules.
func (a *App) BuilderCapabilities() []buildercapability.Manifest {
	if a == nil || a.capabilities == nil {
		return nil
	}
	return a.capabilities.All()
}

// ResolveBuilderCapabilities validates one proposed Site composition.
func (a *App) ResolveBuilderCapabilities(selection []buildercapability.Selection, requireExportable bool) (buildercapability.ResolvedSelection, error) {
	if a == nil || a.capabilities == nil {
		return buildercapability.ResolvedSelection{}, nil
	}
	return a.capabilities.Resolve(selection, requireExportable)
}
