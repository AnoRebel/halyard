// Package about tells the window which build it is running in.
package about

import "github.com/AnoRebel/halyard/core/pkg/version"

// Service is bound to the window.
type Service struct{}

// Version is the version of this build.
func (Service) Version() string { return version.Version }
