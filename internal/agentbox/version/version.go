package version

// Version is the CLI's version. A release commit changes it here, and the
// release tag has to match.
var Version = "0.3.0"

// ReleasesURL is the GitHub Releases page a release binary came from, such as
// https://github.com/amxv/agentbox/releases. packaging/cli/build-release.sh
// stamps it, so a fork's releases upgrade from the fork. It is empty in a build
// from source, which has no release to upgrade from.
var ReleasesURL string

// Site serves the install scripts, /install.sh and /install.ps1.
const Site = "https://agentbox.ashray.xyz"
