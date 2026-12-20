package badgekit

import (
	_ "embed"
	"strings"
)

// ThirdPartyNotices are the licences of the software built into BadgARR's
// website, its Silo plug-in and their web pages, and of what the Silo proxy
// serves (internal/notices writes the file; a test keeps it current). Both
// binaries carry it and show it: the website at /third-party-notices.txt,
// the plug-in on its page and with its "licenses" command.
//
//go:embed THIRD_PARTY_NOTICES.txt
var ThirdPartyNotices string

// siloRatingIconsLicense is the licence of the Silo Rating Icons userscript
// (RatingIconsDir's commit), which the Silo proxy serves as published.
//
//go:embed silo-rating-icons-LICENSE.txt
var siloRatingIconsLicense string

// SiloRatingIconsLicense is that licence as it is published.
func SiloRatingIconsLicense() string { return strings.TrimSpace(siloRatingIconsLicense) }

// SiloRatingIconsCommit is the userscript's commit, from RatingIconsDir.
func SiloRatingIconsCommit() string {
	const marker = "/silo-rating-icons/"
	i := strings.Index(RatingIconsDir, marker)
	if i < 0 {
		return ""
	}
	rest := RatingIconsDir[i+len(marker):]
	if j := strings.IndexByte(rest, '/'); j >= 0 {
		rest = rest[:j]
	}
	return rest
}
