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
	RoleStaff    Role = "staff"

	// RoleAdmin is the back-office role. It can never be chosen at registration;
	// admin accounts are provisioned by the bootstrap (root admin) or by an existing root admin.
	RoleAdmin Role = "admin"
)

func ParseRole(raw string) (Role, error) {
	switch Role(strings.ToLower(strings.TrimSpace(raw))) {
	case RoleClinic:
		return RoleClinic, nil
	default:
		return "", errx.New("invalid_role", "role must be clinic", errx.ErrInvalid)
	}
}

func (r Role) Valid() bool {
	return r == RoleClinic
}

// ParseAnyRole accepts every role that may appear in a session or token (including admin and staff).
// Registration must keep using ParseRole, which rejects admin and staff.
func ParseAnyRole(raw string) (Role, error) {
	switch Role(strings.ToLower(strings.TrimSpace(raw))) {
	case RoleAdmin:
		return RoleAdmin, nil
	case RoleStaff:
		return RoleStaff, nil
	case RolePersonal:
		return RoleClinic, nil
	default:
		return ParseRole(raw)
	}
}

func (r Role) IsAdmin() bool       { return r == RoleAdmin }
func (r Role) IsStaff() bool       { return r == RoleStaff }
func (r Role) IsClinicOwner() bool { return r == RoleClinic }
