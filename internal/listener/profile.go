package listener

import "github.com/mrpoundsign/TownCrier/pkg/platform"

// ProfileURL returns the canonical web profile/channel URL for a given platform user.
// Returns an empty string if the platform or identity is empty, invalid, or unsupported.
func ProfileURL(platformName, username, userID string) string {
	return platform.ProfileURL(platformName, username, userID)
}
