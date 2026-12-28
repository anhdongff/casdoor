package object

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/RaoH37/gosoap/v2/zadmin"
	"github.com/RaoH37/gosoap/v2/zimbraConnector"
)

const zimbraAdminPort = 7071

// the token is renewed a bit before the server drops it
const zimbraTokenMargin = time.Minute

var (
	ErrZimbraLoginRequired = errors.New("the Zimbra admin session is missing or expired, please sign in to Zimbra again")

	// one session per LDAP configuration, keyed by Ldap.Id
	zimbraSessions sync.Map
)

type zimbraSession struct {
	mu        sync.Mutex
	url       string
	client    *zadmin.ZAdmin
	expiresAt time.Time
}

func getZimbraSession(ldapId string) *zimbraSession {
	session, _ := zimbraSessions.LoadOrStore(ldapId, &zimbraSession{})
	return session.(*zimbraSession)
}

func getZimbraAdminUrl(ldap *Ldap) string {
	return fmt.Sprintf("https://%s:%d/service/admin/soap", ldap.Host, zimbraAdminPort)
}

func newZimbraAdmin(url string, login string, password string, ldap *Ldap) *zadmin.ZAdmin {
	opts := []zadmin.ZAdminOption{zadmin.WithTimeout(30 * time.Second)}
	if ldap.AllowSelfSignedCert {
		opts = append(opts, zadmin.WithInsecureMode())
	}
	return zadmin.NewZAdmin(url, login, password, opts...)
}

// SignInZimbraAdmin authenticates once and keeps only the token, the password is not stored.
func SignInZimbraAdmin(ldapId string, login string, password string) error {
	ldap, err := GetLdap(ldapId)
	if err != nil {
		return err
	}
	if ldap == nil {
		return fmt.Errorf("the LDAP: %s does not exist", ldapId)
	}

	url := getZimbraAdminUrl(ldap)

	// this client holds the password inside, so it only lives for the authentication
	auth := newZimbraAdmin(url, login, password, ldap)
	resp, err := auth.AuthRequest()
	if err != nil {
		return errors.New("signing in to Zimbra failed")
	}

	token := auth.GetToken()
	if token == "" && resp != nil && len(resp.Content.TOKEN) > 0 {
		token = resp.Content.TOKEN[0].Content
	}
	if token == "" {
		return errors.New("signing in to Zimbra failed")
	}

	client := newZimbraAdmin(url, login, "", ldap)
	client.SetToken(token)

	parsed := client.GetParsedToken()
	expiresAt := time.Now().Add(time.Duration(resp.Content.Lifetime) * time.Millisecond)
	if parsed != nil && !parsed.ExpireAt().IsZero() {
		expiresAt = parsed.ExpireAt()
	}

	session := getZimbraSession(ldapId)
	session.mu.Lock()
	session.url = url
	session.client = client
	session.expiresAt = expiresAt.Add(-zimbraTokenMargin)
	session.mu.Unlock()

	return nil
}

// WithZimbraAdmin runs f with the signed-in client of the LDAP configuration.
func WithZimbraAdmin(ldapId string, f func(client *zadmin.ZAdmin) error) error {
	session := getZimbraSession(ldapId)

	session.mu.Lock()
	client := session.client
	valid := client != nil && time.Now().Before(session.expiresAt)
	session.mu.Unlock()

	if !valid {
		return ErrZimbraLoginRequired
	}

	err := f(client)
	if err != nil && isZimbraAuthFault(err) {
		ClearZimbraSession(ldapId)
		return ErrZimbraLoginRequired
	}
	return err
}

func ClearZimbraSession(ldapId string) {
	zimbraSessions.Delete(ldapId)
}

func HasZimbraSession(ldapId string) bool {
	session := getZimbraSession(ldapId)
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.client != nil && time.Now().Before(session.expiresAt)
}

func isZimbraAuthFault(err error) bool {
	return zimbraConnector.IsFault(err, "service.AUTH_EXPIRED") ||
		zimbraConnector.IsFault(err, "service.AUTH_REQUIRED")
}
