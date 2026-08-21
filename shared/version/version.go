// Package version holds the UI build version shown as a watermark in the
// HMI and IPC dashboard. Format: major.minor.yyyymmdd.iteration — bump
// major/minor on significant updates; date and iteration are stamped by
// scripts/build.sh via -ldflags on every build.
package version

var (
	Major     = "0"
	Minor     = "0"
	Date      = "20260821"
	Iteration = "1"
)

func String() string {
	return Major + "." + Minor + "." + Date + "." + Iteration
}
