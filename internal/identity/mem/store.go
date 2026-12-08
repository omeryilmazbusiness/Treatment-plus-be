package mem

import (
	"bytes"
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/app"
	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clinicname"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

type Store struct {
	mu       sync.Mutex
	accounts map[id.ID]domain.Account // owner accounts keyed by workspace id
	byUser   map[id.ID]domain.Account // all accounts (owner + staff) keyed by user id
	byEmail  map[string]id.ID         // email -> user id
	titles   map[id.ID]string         // staff user id -> title
	disabled map[id.ID]*time.Time     // user id -> disabled_at
	sessions map[id.ID]domain.Session
	terms    map[id.ID][]domain.TermsAcceptance // user id -> acceptances
}

func New() *Store {
	return &Store{
		accounts: make(map[id.ID]domain.Account),
		byUser:   make(map[id.ID]domain.Account),
		byEmail:  make(map[string]id.ID),
		titles:   make(map[id.ID]string),
		disabled: make(map[id.ID]*time.Time),
		sessions: make(map[id.ID]domain.Session),
		terms:    make(map[id.ID][]domain.TermsAcceptance),
	}
}

func (s *Store) GetVisible(ctx context.Context, workspaceID id.ID) (domain.Workspace, error) {
	if cid := ctxkey.ClinicID(ctx); cid != "" && cid != workspaceID.String() {
		return domain.Workspace{}, errx.ErrNotFound
	}
	acc, err := s.FindByWorkspaceID(ctx, workspaceID)
	if err != nil {
		return domain.Workspace{}, err
	}
	return acc.Workspace, nil
}

func (s *Store) FindByWorkspaceID(_ context.Context, workspaceID id.ID) (domain.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.accounts[workspaceID]
	if !ok {
		return domain.Account{}, errx.ErrNotFound
	}
	return acc, nil
}

func (s *Store) FindByUserAndWorkspace(_ context.Context, userID, workspaceID id.ID) (domain.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.byUser[userID]
	if !ok || acc.Workspace.ID != workspaceID {
		return domain.Account{}, errx.ErrNotFound
	}
	return acc, nil
}

func (s *Store) FindByEmail(_ context.Context, email string) (domain.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	uid, ok := s.byEmail[email]
	if !ok {
		return domain.Account{}, errx.ErrNotFound
	}
	acc, ok := s.byUser[uid]
	if !ok {
		return domain.Account{}, errx.ErrNotFound
	}
	return acc, nil
}

func (s *Store) IsUserDisabled(_ context.Context, userID id.ID) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.byUser[userID]; !ok {
		return true, nil
	}
	return s.disabled[userID] != nil, nil
}

func (s *Store) ListStaff(_ context.Context, workspaceID id.ID) ([]domain.StaffMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.StaffMember, 0, domain.MaxStaffPerClinic)
	for _, acc := range s.byUser {
		if acc.Workspace.ID == workspaceID && acc.Role == domain.RoleStaff {
			var dis *time.Time
			if t := s.disabled[acc.User.ID]; t != nil {
				cp := *t
				dis = &cp
			}
			out = append(out, domain.StaffMember{
				ID:          acc.User.ID,
				WorkspaceID: workspaceID,
				Email:       acc.User.Email,
				Name:        acc.User.Name,
				Title:       s.titles[acc.User.ID],
				Role:        domain.RoleStaff,
				DisabledAt:  dis,
				CreatedAt:   acc.User.CreatedAt,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (s *Store) CreateStaff(_ context.Context, params app.StaffCreateParams) (domain.StaffMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ownerAcc, ok := s.accounts[params.WorkspaceID]
	if !ok {
		return domain.StaffMember{}, errx.ErrNotFound
	}
	if _, exists := s.byEmail[params.Email]; exists {
		return domain.StaffMember{}, errx.New("email_taken", "email already registered", errx.ErrConflict)
	}
	count := 0
	for _, acc := range s.byUser {
		if acc.Workspace.ID == params.WorkspaceID && acc.Role == domain.RoleStaff {
			count++
		}
	}
	if count >= params.MaxStaff {
		return domain.StaffMember{}, domain.ErrStaffLimitReached
	}
	acc := domain.Account{
		User: domain.User{
			ID:           params.UserID,
			Email:        params.Email,
			Name:         params.FullName,
			PasswordHash: params.PasswordHash,
			CreatedAt:    params.CreatedAt,
		},
		Workspace: ownerAcc.Workspace,
		Role:      domain.RoleStaff,
	}
	s.byUser[params.UserID] = acc
	s.byEmail[params.Email] = params.UserID
	s.titles[params.UserID] = params.Title
	return domain.StaffMember{
		ID:          params.UserID,
		WorkspaceID: params.WorkspaceID,
		Email:       params.Email,
		Name:        params.FullName,
		Title:       params.Title,
		Role:        domain.RoleStaff,
		CreatedAt:   params.CreatedAt,
	}, nil
}

func (s *Store) UpdateStaff(_ context.Context, workspaceID, staffUserID id.ID, params app.StaffUpdateParams) (domain.StaffMember, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.byUser[staffUserID]
	if !ok || acc.Workspace.ID != workspaceID || acc.Role != domain.RoleStaff {
		return domain.StaffMember{}, errx.ErrNotFound
	}
	if params.FullName != nil {
		acc.User.Name = *params.FullName
	}
	if params.PasswordHash != nil {
		acc.User.PasswordHash = *params.PasswordHash
		for k, sess := range s.sessions {
			if sess.UserID == staffUserID && sess.RevokedAt == nil {
				t := params.UpdatedAt
				sess.RevokedAt = &t
				s.sessions[k] = sess
			}
		}
	}
	if params.Title != nil {
		s.titles[staffUserID] = *params.Title
	}
	if params.Disabled != nil {
		if *params.Disabled {
			if s.disabled[staffUserID] == nil {
				t := params.UpdatedAt
				s.disabled[staffUserID] = &t
			}
			for k, sess := range s.sessions {
				if sess.UserID == staffUserID && sess.RevokedAt == nil {
					t := params.UpdatedAt
					sess.RevokedAt = &t
					s.sessions[k] = sess
				}
			}
		} else {
			delete(s.disabled, staffUserID)
		}
	}
	s.byUser[staffUserID] = acc
	var dis *time.Time
	if t := s.disabled[staffUserID]; t != nil {
		cp := *t
		dis = &cp
	}
	return domain.StaffMember{
		ID:          acc.User.ID,
		WorkspaceID: workspaceID,
		Email:       acc.User.Email,
		Name:        acc.User.Name,
		Title:       s.titles[staffUserID],
		Role:        domain.RoleStaff,
		DisabledAt:  dis,
		CreatedAt:   acc.User.CreatedAt,
	}, nil
}

func (s *Store) DeleteStaff(_ context.Context, workspaceID, staffUserID id.ID, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc, ok := s.byUser[staffUserID]
	if !ok || acc.Workspace.ID != workspaceID || acc.Role != domain.RoleStaff {
		return errx.ErrNotFound
	}
	for k, sess := range s.sessions {
		if sess.UserID == staffUserID && sess.RevokedAt == nil {
			t := now
			sess.RevokedAt = &t
			s.sessions[k] = sess
		}
	}
	delete(s.byEmail, acc.User.Email)
	delete(s.byUser, staffUserID)
	delete(s.titles, staffUserID)
	delete(s.disabled, staffUserID)
	delete(s.terms, staffUserID)
	return nil
}

func (s *Store) IsClinicNameTaken(_ context.Context, excludeWorkspaceID id.ID, name string) (bool, error) {
	if strings.TrimSpace(name) == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for wid, acc := range s.accounts {
		if acc.Role == domain.RoleAdmin {
			continue
		}
		if !excludeWorkspaceID.IsZero() && wid == excludeWorkspaceID {
			continue
		}
		if clinicname.Matches(name, acc.Workspace.Name) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) GetLatestTermsAcceptance(_ context.Context, userID id.ID) (domain.TermsAcceptance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.terms[userID]
	if len(list) == 0 {
		return domain.TermsAcceptance{}, errx.ErrNotFound
	}
	latest := list[0]
	for _, item := range list[1:] {
		if item.AcceptedAt.After(latest.AcceptedAt) {
			latest = item
		}
	}
	return latest, nil
}

func (s *Store) GetByRefreshHash(_ context.Context, hash []byte) (domain.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.sessions {
		if bytes.Equal(sess.RefreshHash, hash) {
			return sess, nil
		}
	}
	return domain.Session{}, errx.ErrNotFound
}

func (s *Store) WithinTx(ctx context.Context, fn func(context.Context, app.WriteTx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	accounts := cloneAccounts(s.accounts)
	byUser := cloneAccounts(s.byUser)
	byEmail := cloneIDs(s.byEmail)
	sessions := cloneSessions(s.sessions)
	terms := cloneTerms(s.terms)

	err := fn(ctx, &writeTx{store: s})
	if err != nil {
		s.accounts = accounts
		s.byUser = byUser
		s.byEmail = byEmail
		s.sessions = sessions
		s.terms = terms
	}
	return err
}

type writeTx struct {
	store *Store
}

func (t *writeTx) CreateAccount(_ context.Context, account domain.Account) error {
	if _, ok := t.store.byEmail[account.User.Email]; ok {
		return errx.New("email_taken", "email already registered", errx.ErrConflict)
	}
	t.store.accounts[account.Workspace.ID] = account
	t.store.byUser[account.User.ID] = account
	t.store.byEmail[account.User.Email] = account.User.ID
	return nil
}

func (t *writeTx) SaveGoogleProfile(_ context.Context, userID id.ID, googleSub, fullName, avatarURL string) error {
	acc, ok := t.store.byUser[userID]
	if !ok {
		return errx.ErrNotFound
	}
	if googleSub != "" {
		acc.User.GoogleSub = googleSub
	}
	if fullName != "" {
		acc.User.Name = fullName
	}
	if avatarURL != "" {
		acc.User.AvatarURL = avatarURL
	}
	t.store.byUser[userID] = acc
	if ownerAcc, ok := t.store.accounts[acc.Workspace.ID]; ok && ownerAcc.User.ID == userID {
		t.store.accounts[acc.Workspace.ID] = acc
	}
	return nil
}

func (t *writeTx) RecordTermsAcceptance(_ context.Context, acc domain.TermsAcceptance) error {
	list := t.store.terms[acc.UserID]
	for _, existing := range list {
		if existing.Version == acc.Version {
			return nil
		}
	}
	t.store.terms[acc.UserID] = append(list, acc)
	return nil
}

func (t *writeTx) SaveSession(_ context.Context, session domain.Session) error {
	t.store.sessions[session.ID] = session
	return nil
}

func (t *writeTx) MarkReused(_ context.Context, sessionID id.ID, at time.Time) error {
	sess, ok := t.store.sessions[sessionID]
	if !ok {
		return errx.ErrNotFound
	}
	if sess.ReusedAt != nil || sess.RevokedAt != nil {
		return domain.ErrRefreshReused
	}
	sess.ReusedAt = &at
	t.store.sessions[sessionID] = sess
	return nil
}

func (t *writeTx) RevokeFamily(_ context.Context, familyID id.ID, at time.Time) error {
	for k, sess := range t.store.sessions {
		if sess.FamilyID == familyID && sess.RevokedAt == nil {
			sess.RevokedAt = &at
			t.store.sessions[k] = sess
		}
	}
	return nil
}

func cloneAccounts(in map[id.ID]domain.Account) map[id.ID]domain.Account {
	out := make(map[id.ID]domain.Account, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneIDs(in map[string]id.ID) map[string]id.ID {
	out := make(map[string]id.ID, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneSessions(in map[id.ID]domain.Session) map[id.ID]domain.Session {
	out := make(map[id.ID]domain.Session, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneTerms(in map[id.ID][]domain.TermsAcceptance) map[id.ID][]domain.TermsAcceptance {
	out := make(map[id.ID][]domain.TermsAcceptance, len(in))
	for k, v := range in {
		cp := make([]domain.TermsAcceptance, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}
