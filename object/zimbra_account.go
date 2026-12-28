package object

import (
	"errors"
	"fmt"
	"strings"

	"github.com/RaoH37/gosoap/v2/zadmin"
	"github.com/RaoH37/gosoap/v2/zimbraCommon"
	"github.com/RaoH37/gosoap/v2/zimbraConnector"
)

var (
	ErrZimbraInvalidInput    = errors.New("invalid Zimbra account request")
	ErrZimbraAccountExists   = errors.New("the Zimbra account already exists")
	ErrZimbraAccountNotFound = errors.New("the Zimbra account does not exist")
	ErrZimbraInvalidPassword = errors.New("the Zimbra password does not satisfy the password policy")
	ErrZimbraPermDenied      = errors.New("the Zimbra admin is not allowed to do this")
	ErrZimbraRequestFailed   = errors.New("the Zimbra request failed")
)

var zimbraAccountStatuses = map[string]bool{
	"active": true, "closed": true, "locked": true,
	"lockout": true, "maintenance": true, "pending": true,
}

// toZimbraError keeps the text of the library out of the result, it can carry the request
func toZimbraError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case isZimbraAuthFault(err):
		return ErrZimbraLoginRequired
	case zimbraConnector.IsFault(err, "account.ACCOUNT_EXISTS"):
		return ErrZimbraAccountExists
	case zimbraConnector.IsFault(err, "account.NO_SUCH_ACCOUNT"):
		return ErrZimbraAccountNotFound
	case zimbraConnector.IsFault(err, "account.INVALID_PASSWORD"):
		return ErrZimbraInvalidPassword
	case zimbraConnector.IsFault(err, "service.PERM_DENIED"):
		return ErrZimbraPermDenied
	}
	return fmt.Errorf("%w (%s)", ErrZimbraRequestFailed, zimbraConnector.FaultCode(err))
}

func getZimbraAccountId(client *zadmin.ZAdmin, email string) (string, error) {
	resp, err := client.GetAccountRequest("", email, nil, false)
	if err != nil {
		return "", err
	}
	if resp == nil || len(resp.Content.Account) == 0 || resp.Content.Account[0].ID == "" {
		return "", ErrZimbraAccountNotFound
	}
	return resp.Content.Account[0].ID, nil
}

// UpdateZimbraAccountStatus sets zimbraAccountStatus of the account with this address.
func UpdateZimbraAccountStatus(ldapId string, email string, status string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	status = strings.ToLower(strings.TrimSpace(status))
	if ldapId == "" || email == "" || !zimbraAccountStatuses[status] {
		return ErrZimbraInvalidInput
	}

	var failure error
	err := WithZimbraAdmin(ldapId, func(client *zadmin.ZAdmin) error {
		id, err := getZimbraAccountId(client, email)
		if err != nil {
			failure = err
			return err
		}
		return client.ModifyAccountRequest(id, zimbraCommon.BuildAttrsNode(map[string]string{
			"zimbraAccountStatus": status,
		}))
	})
	if errors.Is(err, ErrZimbraLoginRequired) || errors.Is(failure, ErrZimbraAccountNotFound) {
		return err
	}
	return toZimbraError(err)
}

// getZimbraAccountAttrs maps what a Casdoor user has to the attributes of a Zimbra account.
func getZimbraAccountAttrs(user *User) map[string]string {
	attrs := map[string]string{
		"displayName": user.DisplayName,
		"givenName":   user.FirstName,
		"sn":          user.LastName,
		"title":       user.Title,
		"mobile":      user.Phone,
		"l":           user.Location,
		"street":      strings.Join(user.Address, ", "),
		"description": user.Bio,
	}

	for name, value := range attrs {
		value = strings.TrimSpace(value)
		if value == "" {
			delete(attrs, name)
		} else {
			attrs[name] = value
		}
	}
	return attrs
}

// CreateZimbraAccount creates the mailbox of a Casdoor user, the address is the email of the user.
func CreateZimbraAccount(ldapId string, userId string, zimbraPassword string) (string, error) {
	if ldapId == "" || userId == "" || zimbraPassword == "" {
		return "", ErrZimbraInvalidInput
	}

	user, err := GetUser(userId)
	if err != nil {
		return "", err
	}
	if user == nil {
		return "", fmt.Errorf("the user: %s does not exist", userId)
	}

	email := strings.ToLower(strings.TrimSpace(user.Email))
	if email == "" {
		return "", ErrZimbraInvalidInput
	}

	var zimbraId string
	err = WithZimbraAdmin(ldapId, func(client *zadmin.ZAdmin) error {
		resp, err := client.CreateAccountRequest(email, zimbraPassword, zimbraCommon.BuildAttrsNode(getZimbraAccountAttrs(user)))
		if err != nil {
			return err
		}
		if resp != nil && len(resp.Content.Account) > 0 {
			zimbraId = resp.Content.Account[0].ID
		}
		return nil
	})
	if errors.Is(err, ErrZimbraLoginRequired) {
		return "", err
	}
	return zimbraId, toZimbraError(err)
}
