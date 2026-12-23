//go:build !darwin || ios

package credstore

import "errors"

type unsupportedVault struct{}

func NewDarwinDataProtectionVault(string) Vault { return unsupportedVault{} }

func (unsupportedVault) Mode() ProtectionMode { return ModeKeychainDataProtection }
func (unsupportedVault) Get(string) ([]byte, error) {
	return nil, errors.ErrUnsupported
}
func (unsupportedVault) Create(string, []byte) error { return errors.ErrUnsupported }
func (unsupportedVault) Delete(string) error         { return errors.ErrUnsupported }
