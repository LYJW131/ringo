//go:build js || ios

package credvault

import "ringo/internal/credstore"

// New returns nil on targets without a desktop OS credential vault.
func New() credstore.Vault { return nil }
