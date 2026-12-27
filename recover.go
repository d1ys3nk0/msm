package main

import (
	"context"
	"fmt"
	"io"
)

func recoverSnapshot(ctx context.Context, path string, all, dry bool, in io.Reader, out, errOut io.Writer) int {
	fmt.Fprintln(errOut, "msm: recovery is not implemented yet")
	return 1
}
