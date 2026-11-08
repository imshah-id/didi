package cli

import (
	"context"
	"fmt"
)

func (a *app) cmdBackup(ctx context.Context, args []string) int {
	fs := a.flags("backup")
	pos, ok := a.parse(fs, args)
	if !ok {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi backup <empty-dir>")
		return 2
	}
	res, err := a.db.Backup(ctx, pos[0])
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	fmt.Fprintf(a.stdout, "backup written to %s: database %.1f MB (revision %d), %d original file(s)\n",
		res.Dir, float64(res.DBBytes)/1e6, res.Revision, res.Originals)
	fmt.Fprintln(a.stdout, "restore: didi --data", res.Dir, "<command>   (or copy the directory over the data dir)")
	return 0
}
