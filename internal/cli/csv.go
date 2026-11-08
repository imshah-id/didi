package cli

import "github.com/phbpx/didi/internal/csvout"

// csvOut writes a table in the dialect chosen by --locale and returns the
// exit code, so commands can `return a.csvOut(t)`.
func (a *app) csvOut(t csvout.Table) int {
	if err := csvout.Write(a.stdout, t, csvout.Options{Locale: a.locale}); err != nil {
		return a.fail(err)
	}
	return 0
}
