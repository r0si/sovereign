// Package buildinfo carries facts about the build that are stamped into the
// binary at link time.
//
// The values here are plain vars so they can be overridden with
// -ldflags "-X github.com/r0si/sovereign/internal/buildinfo.Repo=<owner>/<name>".
// A builder can inject github.repository, so a fork publishes and updates
// against its own repository without a code change.
package buildinfo

// Repo is the GitHub repository that publishes the Sovereign releases. The
// update checker uses it as the default source for version checks and for
// the release page link the operator is shown.
//
// The default points at the upstream repository; a fork overrides it at
// build time.
var Repo = "r0si/sovereign"
