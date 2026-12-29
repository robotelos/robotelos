// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import "strings"

// The original files have identical Git blobs at the pinned Robotelos-arc
// import and Systems42 Dashboard v0.24.0. That upstream explicitly grants
// MIT for its scripts, dashboard.sh and Makefile. See arc-import-provenance.md.
var systems42MITSourceBlobs = map[string]string{
	"Makefile": "68faeae9e5c751a065ec77615c2424f36fbff8cf",
	"_system/scripts/concept-cluster-audit.py":           "74aedcb40d06a3f473c0e1efba0cd96ae158267b",
	"_system/scripts/delivery.py":                        "07dbe542eaf194c3ac8f2a2b15be8429e02716c0",
	"_system/scripts/fr_hierarchy.py":                    "16c3abd3665d8cfabe71e95e5c32923cdb57404d",
	"_system/scripts/key_migration.py":                   "ef99211c50ace8b63a7a693029f6c60cd0e2c60d",
	"_system/scripts/metamodel-lint.py":                  "abac48c1db6f8f6fe3f8694b5dbede965c189a7e",
	"_system/scripts/metamodel.py":                       "40a84fecc83107946c982950d2ca5c4d00e61ab2",
	"_system/scripts/migrate-decisions.py":               "731840945e1c8157a6629d1ff0e43c301c765137",
	"_system/scripts/migrate-domain-terms.py":            "081b29402e6e6dd1e99a5c55c8684176c21629f2",
	"_system/scripts/migrate-keys.py":                    "984de097056b158eef0438564e1733412accb355",
	"_system/scripts/migrate-requirements.py":            "5e69d3f1eb93ebaf6a2652d65afd8f01f0fd7943",
	"_system/scripts/migrate-roadmap.py":                 "2877bce705e9c5feb0472b56372ead728e1ca069",
	"_system/scripts/migrate-stereotypes.py":             "7f8d03669d50d9c6d9aac0d0f13e911b89500328",
	"_system/scripts/new-page.py":                        "8f61923383a612352576701a73464c5795cdb6eb",
	"_system/scripts/new-project.sh":                     "26288a67c4967e1c8155e855322a9a2cc66d22ab",
	"_system/scripts/roadmap.py":                         "611da96dee01e7d9b67e231c36bc8ff740f30bdb",
	"_system/scripts/stereotype_migration.py":            "83ec43627201b09b3518fbdea957352e4375bd2b",
	"_system/scripts/test-new-project.sh":                "b29651390a65f287cb0931bd38fd75b9219ce2ae",
	"_system/scripts/tests/test_delivery.py":             "e670b8c25c2f5beb5cc95ab67d7ce5693162678d",
	"_system/scripts/tests/test_domain_migration.py":     "c2db68dd0334d5268e4ac917924ecbc546ec77b4",
	"_system/scripts/tests/test_key_migration.py":        "8b754ac826fed6d504579c1c95a4c6940dce9143",
	"_system/scripts/tests/test_metamodel_lint.py":       "b2c7e4c1b3383ceb1b68bb0b4ef96db6b7676012",
	"_system/scripts/tests/test_new_page.py":             "6782979e69cbfa29cb1c54a63159ebf55d69e225",
	"_system/scripts/tests/test_roadmap_migration.py":    "32db21e27fdf098e3605b803f457656b4e533225",
	"_system/scripts/tests/test_skill_contract.py":       "4233abfb8d5977057310292506b9c53fafee02da",
	"_system/scripts/tests/test_stereotype_migration.py": "dcefc7f442c9c5f9d7084c50b84011b1ae4a7d4c",
	"dashboard.sh": "d3498a0ccb8d28a1e4ad127925a429bce3dbaf13",
}

func classifyImportOwnership(path, sourceBlob string) (owner, license string) {
	if reviewed, exists := systems42MITSourceBlobs[path]; exists && reviewed == sourceBlob {
		return "Systems42 contributors", "MIT per Systems42 Dashboard v0.24.0 LICENSE-MIT"
	}
	if strings.HasPrefix(path, "_system/scripts/") {
		return "source ownership not yet classified", "review required; retain source bytes and notices"
	}
	return classifyContentOwner(path), classifyLicenseScope(path)
}
