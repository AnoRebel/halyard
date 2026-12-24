//go:build !unix

package mobile

import (
	"errors"
	"os"
)

func dup(*os.File) (*os.File, error) { return nil, errors.ErrUnsupported } // Android only
