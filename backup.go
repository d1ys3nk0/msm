package main

import (
	"context"
	"fmt"
	"io"
)

func backup(ctx context.Context, path string, all bool, out, errOut io.Writer) int {
	fmt.Fprintln(errOut, "msm: backup is not implemented yet")
	return 1
}
