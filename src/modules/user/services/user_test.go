package services

import (
	"backend/src/repository"
	"errors"
	"slices"
	"testing"
)

func TestRoleRules(t *testing.T) {
	cases := []struct {
		caller, role string
		want         error
	}{
		{repository.RoleAdmin, repository.RoleUser, nil},
		{repository.RoleOwner, repository.RoleUser, nil},
		{repository.RoleOwner, repository.RoleWarehouse, nil},
		{repository.RoleOwner, repository.RoleAdmin, nil},
		{repository.RoleAdmin, repository.RoleAdmin, ErrForbidden}, // admin tidak boleh mengelola staf
		{repository.RoleAdmin, repository.RoleOwner, ErrForbidden}, // celah lama: admin → owner
		{repository.RoleOwner, repository.RoleOwner, ErrForbidden}, // owner tidak dikelola lewat /users
		{repository.RoleAdmin, repository.RoleCS, ErrForbidden},
		{repository.RoleOwner, "superadmin", ErrValidation},
	}
	for _, c := range cases {
		err := checkRole(c.caller, c.role)
		if (c.want == nil) != (err == nil) || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("checkRole(%s, %s) = %v, want %v", c.caller, c.role, err, c.want)
		}
	}
}

func TestListRoles(t *testing.T) {
	everyone := append([]string{repository.RoleUser}, repository.StaffRoles...)
	cases := []struct {
		caller, raw string
		want        []string
		err         error
	}{
		{repository.RoleOwner, "", everyone, nil},
		{repository.RoleAdmin, "", []string{repository.RoleUser}, nil},
		{repository.RoleAdmin, "user", []string{repository.RoleUser}, nil},
		{repository.RoleOwner, " owner , admin ", []string{repository.RoleOwner, repository.RoleAdmin}, nil},
		{repository.RoleAdmin, "admin", nil, ErrForbidden},
		{repository.RoleAdmin, "user,owner", nil, ErrForbidden},
		{repository.RoleOwner, "user,", nil, ErrValidation},
		{repository.RoleOwner, "superadmin", nil, ErrValidation},
	}
	for _, c := range cases {
		got, err := listRoles(c.caller, c.raw)
		if !errors.Is(err, c.err) || !slices.Equal(got, c.want) {
			t.Errorf("listRoles(%s, %q) = %v, %v; want %v, %v", c.caller, c.raw, got, err, c.want, c.err)
		}
	}
}
