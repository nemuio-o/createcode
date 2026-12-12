//go:build darwin && cgo

package config

import (
	"errors"
	"fmt"

	"github.com/keybase/go-keychain"
)

func platformKEKBackends(string) []kekBackend {
	return []kekBackend{&keychainKEKBackend{}}
}

type keychainKEKBackend struct{}

func (b *keychainKEKBackend) Name() string { return kekBackendKeychain }

func (b *keychainKEKBackend) Available() error { return nil }

func keychainKEKItem(kid string) keychain.Item {
	item := keychain.NewItem()
	item.SetSecClass(keychain.SecClassGenericPassword)
	item.SetService(keyringServiceName)
	item.SetAccount(keyringAccount(kid))
	item.SetLabel("CreateCode credential store master key")
	item.SetSynchronizable(keychain.SynchronizableNo)
	item.SetAccessible(keychain.AccessibleWhenUnlockedThisDeviceOnly)
	return item
}

func keychainKEKQuery(kid string) keychain.Item {
	query := keychain.NewItem()
	query.SetSecClass(keychain.SecClassGenericPassword)
	query.SetService(keyringServiceName)
	query.SetAccount(keyringAccount(kid))
	return query
}

func (b *keychainKEKBackend) Store(kid string, key []byte) error {
	if !validKID(kid) || len(key) != kekSize {
		return errors.New("invalid master key")
	}

	if err := keychain.DeleteGenericPasswordItem(keyringServiceName, keyringAccount(kid)); err != nil &&
		!errors.Is(err, keychain.ErrorItemNotFound) {
		return fmt.Errorf("keychain delete before store: %w", err)
	}
	item := keychainKEKItem(kid)
	item.SetData(key)
	err := keychain.AddItem(item)
	if err != nil && !errors.Is(err, keychain.ErrorDuplicateItem) {

		plain := keychainKEKItem(kid)
		plain.SetAccessible(keychain.AccessibleDefault)
		plain.SetData(key)
		err = keychain.AddItem(plain)
	}
	if err != nil {
		if !errors.Is(err, keychain.ErrorDuplicateItem) {
			return fmt.Errorf("keychain add: %w", err)
		}
		update := keychain.NewItem()
		update.SetData(key)
		update.SetLabel("CreateCode credential store master key")
		if err := keychain.UpdateItem(keychainKEKQuery(kid), update); err != nil {
			return fmt.Errorf("keychain update: %w", err)
		}
	}
	return nil
}

func (b *keychainKEKBackend) Load(kid string) ([]byte, error) {
	if !validKID(kid) {
		return nil, errKEKNotFound
	}
	query := keychainKEKQuery(kid)
	query.SetMatchLimit(keychain.MatchLimitOne)
	query.SetReturnData(true)
	results, err := keychain.QueryItem(query)
	if err != nil {
		return nil, fmt.Errorf("keychain query: %w", err)
	}
	if len(results) == 0 {
		return nil, errKEKNotFound
	}
	key := append([]byte(nil), results[0].Data...)
	if len(key) != kekSize {
		zero(key)
		return nil, fmt.Errorf("keychain key for %s has the wrong length", kid)
	}
	return key, nil
}

func (b *keychainKEKBackend) Delete(kid string) error {
	if !validKID(kid) {
		return nil
	}
	err := keychain.DeleteGenericPasswordItem(keyringServiceName, keyringAccount(kid))
	if err == nil || errors.Is(err, keychain.ErrorItemNotFound) {
		return nil
	}
	return fmt.Errorf("keychain delete: %w", err)
}
