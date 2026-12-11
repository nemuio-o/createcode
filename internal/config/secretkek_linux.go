//go:build linux

package config

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

// platformKEKBackends returns the freedesktop.org Secret Service. The caller
// appends the generic file backend.
func platformKEKBackends(string) []kekBackend {
	return []kekBackend{&secretServiceKEKBackend{}}
}

const (
	ssBusName         = "org.freedesktop.secrets"
	ssServicePath     = dbus.ObjectPath("/org/freedesktop/secrets")
	ssServiceIface    = "org.freedesktop.Secret.Service"
	ssSessionIface    = "org.freedesktop.Secret.Session"
	ssCollectionIface = "org.freedesktop.Secret.Collection"
	ssItemIface       = "org.freedesktop.Secret.Item"
	ssPromptIface     = "org.freedesktop.Secret.Prompt"
	ssDefaultAlias    = "default"
	ssItemLabel       = "CreateCode credential store master key"
	ssContentType     = "application/octet-stream"

	ssAttrApplication = "application"
	ssAttrKID         = "createcode-kek"
	ssApplicationID   = "createcode"

	ssCallTimeout   = 3 * time.Second
	ssPromptTimeout = 60 * time.Second
)

// secretServiceKEKBackend stores the master key as a Secret Service item over
// the D-Bus session bus.
type secretServiceKEKBackend struct{}

func (b *secretServiceKEKBackend) Name() string { return kekBackendSecretService }

// kekAttributes is the lookup key for a kid. Attributes are shared with other
// Secret Service clients, so application scopes the search to CreateCode.
func kekAttributes(kid string) map[string]string {
	return map[string]string{
		ssAttrApplication: ssApplicationID,
		ssAttrKID:         kid,
	}
}

// ssSecret mirrors the Secret Service Secret struct (oayays). Exported fields
// let godbus encode and decode it reflectively.
type ssSecret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

// ssSession is one private session-bus connection with an open plain session.
// The session bus is per-user, so the plain transport libsecret clients use is
// the expected choice here; the Secret Service encrypts nothing beyond what
// the bus itself provides.
type ssSession struct {
	conn    *dbus.Conn
	service dbus.BusObject
	session dbus.ObjectPath
}

func (b *secretServiceKEKBackend) connect() (*ssSession, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("%w: no D-Bus session bus: %v", errKEKUnavailable, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), ssCallTimeout)
	defer cancel()
	service := conn.Object(ssBusName, ssServicePath)
	var output dbus.Variant
	var session dbus.ObjectPath
	if err := service.CallWithContext(ctx, ssServiceIface+".OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&output, &session); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("%w: open Secret Service session: %v", errKEKUnavailable, err)
	}
	return &ssSession{conn: conn, service: service, session: session}, nil
}

func (s *ssSession) close() {
	if s == nil {
		return
	}
	if s.session != "" && s.session != "/" {
		ctx, cancel := context.WithTimeout(context.Background(), ssCallTimeout)
		_ = s.conn.Object(ssBusName, s.session).CallWithContext(ctx, ssSessionIface+".Close", 0).Err
		cancel()
	}
	_ = s.conn.Close()
}

func (b *secretServiceKEKBackend) Available() error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("%w: no D-Bus session bus: %v", errKEKUnavailable, err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), ssCallTimeout)
	defer cancel()
	bus := conn.BusObject()
	var owned bool
	if err := bus.CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, ssBusName).Store(&owned); err != nil {
		return fmt.Errorf("%w: query Secret Service owner: %v", errKEKUnavailable, err)
	}
	if owned {
		return nil
	}
	var names []string
	if err := bus.CallWithContext(ctx, "org.freedesktop.DBus.ListActivatableNames", 0).Store(&names); err != nil {
		return fmt.Errorf("%w: list activatable D-Bus names: %v", errKEKUnavailable, err)
	}
	for _, name := range names {
		if name == ssBusName {
			return nil
		}
	}
	return fmt.Errorf("%w: org.freedesktop.secrets is not running and not activatable", errKEKUnavailable)
}

func (s *ssSession) defaultCollection(ctx context.Context) (dbus.ObjectPath, error) {
	var path dbus.ObjectPath
	if err := s.service.CallWithContext(ctx, ssServiceIface+".ReadAlias", 0, ssDefaultAlias).Store(&path); err != nil {
		return "", fmt.Errorf("read default keyring alias: %w", err)
	}
	if path == "" || path == "/" {
		return "", fmt.Errorf("%w: no default keyring", errKEKUnavailable)
	}
	return path, nil
}

func (b *secretServiceKEKBackend) Store(kid string, key []byte) error {
	if !validKID(kid) || len(key) != kekSize {
		return errors.New("invalid master key")
	}
	s, err := b.connect()
	if err != nil {
		return err
	}
	defer s.close()
	ctx, cancel := context.WithTimeout(context.Background(), ssCallTimeout)
	defer cancel()
	collection, err := s.defaultCollection(ctx)
	if err != nil {
		return err
	}
	properties := map[string]dbus.Variant{
		ssItemIface + ".Label":      dbus.MakeVariant(ssItemLabel),
		ssItemIface + ".Attributes": dbus.MakeVariant(kekAttributes(kid)),
	}
	secret := ssSecret{Session: s.session, Parameters: []byte{}, Value: key, ContentType: ssContentType}
	var item, prompt dbus.ObjectPath
	err = s.conn.Object(ssBusName, collection).
		CallWithContext(ctx, ssCollectionIface+".CreateItem", 0, properties, secret, true).
		Store(&item, &prompt)
	if err != nil {
		return fmt.Errorf("store master key in Secret Service: %w", err)
	}
	if prompt != "" && prompt != "/" {
		if err := s.prompt(prompt); err != nil {
			return fmt.Errorf("store master key in Secret Service: %w", err)
		}
	}
	return nil
}

func (b *secretServiceKEKBackend) Load(kid string) ([]byte, error) {
	if !validKID(kid) {
		return nil, errKEKNotFound
	}
	s, err := b.connect()
	if err != nil {
		return nil, err
	}
	defer s.close()
	ctx, cancel := context.WithTimeout(context.Background(), ssCallTimeout)
	defer cancel()
	items, err := s.search(ctx, kekAttributes(kid))
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errKEKNotFound
	}
	// search may have waited on an unlock prompt for far longer than the
	// call timeout, so read the secret under a fresh deadline.
	readCtx, readCancel := context.WithTimeout(context.Background(), ssCallTimeout)
	defer readCancel()
	key, err := s.secretValue(readCtx, items[0])
	if err != nil {
		return nil, err
	}
	if len(key) != kekSize {
		zero(key)
		return nil, fmt.Errorf("Secret Service key for %s has the wrong length", kid)
	}
	return key, nil
}

func (b *secretServiceKEKBackend) Delete(kid string) error {
	if !validKID(kid) {
		return nil
	}
	s, err := b.connect()
	if err != nil {
		return err
	}
	defer s.close()
	ctx, cancel := context.WithTimeout(context.Background(), ssCallTimeout)
	defer cancel()
	items, err := s.search(ctx, kekAttributes(kid))
	if err != nil {
		return err
	}
	for _, item := range items {
		var prompt dbus.ObjectPath
		// Fresh deadline per call: search or a previous delete may have
		// waited on a prompt.
		delCtx, delCancel := context.WithTimeout(context.Background(), ssCallTimeout)
		err := s.conn.Object(ssBusName, item).CallWithContext(delCtx, ssItemIface+".Delete", 0).Store(&prompt)
		delCancel()
		if err != nil {
			return fmt.Errorf("delete Secret Service item: %w", err)
		}
		if prompt != "" && prompt != "/" {
			if err := s.prompt(prompt); err != nil {
				return err
			}
		}
	}
	return nil
}

// search finds items for attrs, unlocking any locked results. It re-searches
// after an unlock prompt so items that only became readable once the user
// confirmed are returned.
func (s *ssSession) search(ctx context.Context, attrs map[string]string) ([]dbus.ObjectPath, error) {
	var unlocked, locked []dbus.ObjectPath
	if err := s.service.CallWithContext(ctx, ssServiceIface+".SearchItems", 0, attrs).Store(&unlocked, &locked); err != nil {
		return nil, fmt.Errorf("search Secret Service items: %w", err)
	}
	if len(locked) == 0 {
		return unlocked, nil
	}
	var newly []dbus.ObjectPath
	var prompt dbus.ObjectPath
	if err := s.service.CallWithContext(ctx, ssServiceIface+".Unlock", 0, locked).Store(&newly, &prompt); err != nil {
		return nil, fmt.Errorf("unlock Secret Service items: %w", err)
	}
	if prompt != "" && prompt != "/" {
		if err := s.prompt(prompt); err != nil {
			return nil, err
		}
	}
	unlocked = append(unlocked, newly...)
	if len(unlocked) > 0 {
		return unlocked, nil
	}
	var after []dbus.ObjectPath
	var stillLocked []dbus.ObjectPath
	againCtx, againCancel := context.WithTimeout(context.Background(), ssCallTimeout)
	defer againCancel()
	if err := s.service.CallWithContext(againCtx, ssServiceIface+".SearchItems", 0, attrs).Store(&after, &stillLocked); err == nil {
		return after, nil
	}
	return nil, nil
}

func (s *ssSession) secretValue(ctx context.Context, item dbus.ObjectPath) ([]byte, error) {
	var secrets map[dbus.ObjectPath]ssSecret
	err := s.service.CallWithContext(ctx, ssServiceIface+".GetSecrets", 0, []dbus.ObjectPath{item}, s.session).Store(&secrets)
	secret, ok := secrets[item]
	if err != nil || !ok {
		if callErr := s.conn.Object(ssBusName, item).
			CallWithContext(ctx, ssItemIface+".GetSecret", 0, s.session).
			Store(&secret); callErr != nil {
			if err != nil {
				return nil, fmt.Errorf("read Secret Service item: %w", err)
			}
			return nil, fmt.Errorf("read Secret Service item: %w", callErr)
		}
	}
	key := append([]byte(nil), secret.Value...)
	zero(secret.Value)
	zero(secret.Parameters)
	return key, nil
}

// prompt asks the user to confirm a Secret Service operation and waits for the
// Prompt.Completed signal. A dismissed prompt is an error.
func (s *ssSession) prompt(path dbus.ObjectPath) error {
	signals := make(chan *dbus.Signal, 8)
	s.conn.Signal(signals)
	defer s.conn.RemoveSignal(signals)
	match := []dbus.MatchOption{
		dbus.WithMatchObjectPath(path),
		dbus.WithMatchInterface(ssPromptIface),
		dbus.WithMatchMember("Completed"),
	}
	if err := s.conn.AddMatchSignal(match...); err != nil {
		return fmt.Errorf("subscribe to the keyring prompt: %w", err)
	}
	defer func() { _ = s.conn.RemoveMatchSignal(match...) }()

	ctx, cancel := context.WithTimeout(context.Background(), ssCallTimeout)
	defer cancel()
	if err := s.conn.Object(ssBusName, path).CallWithContext(ctx, ssPromptIface+".Prompt", 0, "").Err; err != nil {
		return fmt.Errorf("run the keyring prompt: %w", err)
	}
	deadline := time.NewTimer(ssPromptTimeout)
	defer deadline.Stop()
	for {
		select {
		case signal := <-signals:
			if signal == nil {
				return fmt.Errorf("%w: the D-Bus connection closed during the keyring prompt", errKEKUnavailable)
			}
			if signal.Path != path || signal.Name != ssPromptIface+".Completed" {
				continue
			}
			dismissed := false
			if len(signal.Body) > 0 {
				dismissed, _ = signal.Body[0].(bool)
			}
			if dismissed {
				return errors.New("the keyring prompt was dismissed")
			}
			return nil
		case <-deadline.C:
			return errors.New("timed out waiting for the keyring prompt")
		}
	}
}
