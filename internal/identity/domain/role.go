package domain

import (
	"strings"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
)

// Role is the account kind. Authorization reads this; it is never taken from the body after login.
type Role string

const (
	RoleClinic   Role = "clinic"
	RolePersonal Role = "personal"

	// RoleAdmin is the back-office role. It can never be chosen at registration;
	// admin accounts are provisioned by the bootstrap (root admin) or by an existing root admin.
	RoleAdmin Role = "admin"
)

func ParseRole(raw string) (Role, error) {
	switch Role(strings.ToLower(strings.TrimSpace(raw))) {
	case RoleClinic:
		return RoleClinic, nil
	case RolePersonal:
		return RolePersonal, nil
	default:
		return "", errx.New("invalid_role", "role must be clinic or personal", errx.ErrInvalid)
	}
}

func (r Role) Valid() bool {
	return r == RoleClinic || r == RolePersonal
}

// ParseAnyRole accepts every role that may appear in a session or token (including admin).
// Registration must keep using ParseRole, which rejects admin.
func ParseAnyRole(raw string) (Role, error) {
	if Role(strings.ToLower(strings.TrimSpace(raw))) == RoleAdmin {
		return RoleAdmin, nil
	}
	return ParseRole(raw)
}

func (r Role) IsAdmin() bool { return r == RoleAdmin }
