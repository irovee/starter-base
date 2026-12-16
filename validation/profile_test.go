package validation

import (
	"testing"

	"github.com/irovee/starter-base/generated"
	"github.com/irovee/starter-base/swaggercontract"
)

func TestFilterViolationsHTTPOnly(t *testing.T) {
	got := FilterViolations([]Violation{
		{Code: "gin_new"},
		{Code: "raw_sql"},
		{Code: "swagger_contract_removed_search"},
	}, ProfileHTTPOnly)
	if len(got) != 2 || got[0].Code != "gin_new" || got[1].Code != "swagger_contract_removed_search" {
		t.Fatalf("unexpected filter result: %#v", got)
	}
}

func TestValidationRegistryHasUniqueCodes(t *testing.T) {
	seen := map[string]struct{}{}
	for _, def := range Registry() {
		if def.Code == "" || def.Category == "" || def.Description == "" {
			t.Fatalf("incomplete code definition: %#v", def)
		}
		if _, ok := seen[def.Code]; ok {
			t.Fatalf("duplicate code %q", def.Code)
		}
		seen[def.Code] = struct{}{}
	}
}

func TestValidationRegistryCoversGeneratedAndSwaggerCodes(t *testing.T) {
	codes := CodeSet()
	required := []string{
		generated.CodeFileMissing,
		generated.CodeFileExtra,
		generated.CodeFileStale,
		generated.CodeManifestMissing,
		generated.CodeManifestVersion,
		generated.CodeManifestGenerator,
		generated.CodeManifestGeneratorVersion,
		generated.CodeManifestMissingFile,
		generated.CodeManifestDrift,
		generated.CodeManifestUntrackedFile,
		generated.CodeManifestSchema,
		generated.CodeManifestDuplicateFile,
		generated.CodeArtifactOwnership,
		generated.CodeHeaderMissing,
		generated.CodeHeaderVersion,
		swaggercontract.CodeParseFailed,
		swaggercontract.CodeRemovedSearch,
		swaggercontract.CodeListQueryContract,
		swaggercontract.CodeResourceMissing,
		swaggercontract.CodeFieldMissing,
		CodeCompatLegacySearchFieldFile,
		CodeCompatEmptyGoFile,
		CodeCompatLegacySearchField,
		CodeCompatUncheckedRepositoryConstructor,
		CodeCompatGeneratedCRUDRouteUsecase,
		CodeCompatHealthScanFailed,
		CodeCompatResourceContractTests,
		CodeCompatRepositoryContractTests,
		CodeCompatGeneratedManifestError,
		CodeCompatBaseDocMissing,
	}
	for _, code := range required {
		if _, ok := codes[code]; !ok {
			t.Fatalf("validation registry must include emitted code %q", code)
		}
	}
}
