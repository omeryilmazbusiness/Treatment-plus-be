package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/app"
	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type fakeInvalidator struct {
	forgotten []id.ID
}

func (f *fakeInvalidator) Forget(uid id.ID) {
	f.forgotten = append(f.forgotten, uid)
}

func actorCtx(userID, workspaceID id.ID, role domain.Role) context.Context {
	ctx := ctxkey.WithClinicID(context.Background(), workspaceID.String())
	ctx = ctxkey.WithUserID(ctx, userID.String())
	ctx = ctxkey.WithRole(ctx, string(role))
	return ctx
}

func TestStaffCRUDAndMaxTwoLimit(t *testing.T) {
	svc, store := newService(t)
	inv := &fakeInvalidator{}
	svc.WithUserGate(store).WithTokenInvalidator(inv)

	ownerReg, err := svc.Register(context.Background(), app.RegisterInput{
		Name: "Smile Studio", Email: "owner@smile.test", Password: "owner-pass-1", Role: "clinic",
		Clinic:        app.RequiredClinic("+90 555 000 1111"),
		TermsAccepted: true, TermsVersion: domain.CurrentTermsVersion, TermsLocale: "tr",
	})
	if err != nil {
		t.Fatalf("register owner: %v", err)
	}
	ownerCtx := actorCtx(ownerReg.Account.User.ID, ownerReg.Account.Workspace.ID, domain.RoleClinic)

	// 1st staff
	s1, err := svc.CreateStaff(ownerCtx, app.CreateStaffInput{
		Name: "Ayse Yilmaz", Email: "ayse@smile.test", Password: "staff-pass-1", Title: "Koordinator",
	})
	if err != nil {
		t.Fatalf("create staff 1: %v", err)
	}
	if s1.Role != domain.RoleStaff || s1.Title != "Koordinator" || s1.Disabled() {
		t.Fatalf("unexpected staff 1: %+v", s1)
	}

	// 2nd staff
	s2, err := svc.CreateStaff(ownerCtx, app.CreateStaffInput{
		Name: "Mehmet Demir", Email: "mehmet@smile.test", Password: "staff-pass-2", Title: "Asistan",
	})
	if err != nil {
		t.Fatalf("create staff 2: %v", err)
	}

	// 3rd staff must fail with staff_limit_reached (409)
	if _, err := svc.CreateStaff(ownerCtx, app.CreateStaffInput{
		Name: "Zeynep Kaya", Email: "zeynep@smile.test", Password: "staff-pass-3",
	}); !errors.Is(err, domain.ErrStaffLimitReached) {
		t.Fatalf("expected ErrStaffLimitReached, got %v", err)
	}

	// List returns 2 / 2
	list, err := svc.ListStaff(ownerCtx)
	if err != nil {
		t.Fatalf("list staff: %v", err)
	}
	if list.Count != 2 || list.Max != 2 || len(list.Members) != 2 {
		t.Fatalf("unexpected list: %+v", list)
	}

	// Staff login, Me, Refresh, AcceptTerms must stay on staff identity (not owner!)
	loginRes, err := svc.Login(context.Background(), app.LoginInput{
		Email: "ayse@smile.test", Password: "staff-pass-1",
	})
	if err != nil {
		t.Fatalf("staff login: %v", err)
	}
	if loginRes.Account.User.ID != s1.ID || loginRes.Account.User.Role != domain.RoleStaff {
		t.Fatalf("staff login returned wrong identity: %+v", loginRes.Account)
	}
	if loginRes.Account.Workspace.ID != ownerReg.Account.Workspace.ID {
		t.Fatalf("staff workspace mismatch")
	}

	staffCtx := actorCtx(s1.ID, ownerReg.Account.Workspace.ID, domain.RoleStaff)
	me, err := svc.Me(staffCtx)
	if err != nil {
		t.Fatalf("staff me: %v", err)
	}
	if me.User.ID != s1.ID || me.User.Role != domain.RoleStaff {
		t.Fatalf("staff me returned wrong identity: %+v", me)
	}

	refreshed, err := svc.Refresh(context.Background(), loginRes.Tokens.Refresh)
	if err != nil {
		t.Fatalf("staff refresh: %v", err)
	}
	if refreshed.Account.User.ID != s1.ID || refreshed.Account.User.Role != domain.RoleStaff {
		t.Fatalf("staff refresh returned wrong identity: %+v", refreshed.Account)
	}

	// Staff cannot manage staff
	if _, err := svc.ListStaff(staffCtx); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected forbidden for staff ListStaff, got %v", err)
	}
	if _, err := svc.CreateStaff(staffCtx, app.CreateStaffInput{
		Name: "Hack", Email: "hack@smile.test", Password: "staff-pass-9",
	}); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected forbidden for staff CreateStaff, got %v", err)
	}

	// Disable s1 -> blocks login & refresh, invalidates cache, still counts in slot
	disabled := true
	updated, err := svc.UpdateStaff(ownerCtx, s1.ID, app.UpdateStaffInput{Disabled: &disabled})
	if err != nil {
		t.Fatalf("disable staff: %v", err)
	}
	if !updated.Disabled() {
		t.Fatalf("expected s1 disabled")
	}
	if len(inv.forgotten) == 0 || inv.forgotten[len(inv.forgotten)-1] != s1.ID {
		t.Fatalf("expected token cache invalidation for s1")
	}
	if _, err := svc.Login(context.Background(), app.LoginInput{
		Email: "ayse@smile.test", Password: "staff-pass-1",
	}); !errors.Is(err, errx.ErrForbidden) {
		t.Fatalf("expected disabled staff login forbidden, got %v", err)
	}
	if _, err := svc.CreateStaff(ownerCtx, app.CreateStaffInput{
		Name: "Third While Disabled", Email: "third@smile.test", Password: "staff-pass-3",
	}); !errors.Is(err, domain.ErrStaffLimitReached) {
		t.Fatalf("expected disabled staff to keep slot occupied, got %v", err)
	}

	// Delete s2 -> frees slot so a 3rd staff can now be created
	if err := svc.DeleteStaff(ownerCtx, s2.ID); err != nil {
		t.Fatalf("delete s2: %v", err)
	}
	s3, err := svc.CreateStaff(ownerCtx, app.CreateStaffInput{
		Name: "Zeynep Kaya", Email: "zeynep@smile.test", Password: "staff-pass-3", Title: "Hekim",
	})
	if err != nil {
		t.Fatalf("create s3 after delete: %v", err)
	}
	if s3.Email != "zeynep@smile.test" {
		t.Fatalf("unexpected s3: %+v", s3)
	}

	// IDOR: another clinic owner cannot update/delete this clinic's staff
	otherReg, err := svc.Register(context.Background(), app.RegisterInput{
		Name: "Other Clinic", Email: "other@clinic.test", Password: "other-pass-1", Role: "clinic",
		Clinic:        app.RequiredClinic("+90 555 999 8888"),
		TermsAccepted: true, TermsVersion: domain.CurrentTermsVersion, TermsLocale: "tr",
	})
	if err != nil {
		t.Fatalf("register other owner: %v", err)
	}
	otherCtx := actorCtx(otherReg.Account.User.ID, otherReg.Account.Workspace.ID, domain.RoleClinic)
	if err := svc.DeleteStaff(otherCtx, s3.ID); !errors.Is(err, errx.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-clinic staff delete, got %v", err)
	}
}
