package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/clock"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/ctxkey"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

const dummyPassword = "not-a-real-password-used-only-for-timing"

type RegisterInput struct {
	Name          string
	Email         string
	Password      string
	Role          string
	Clinic        ClinicProfile
	TermsAccepted bool
	TermsVersion  string
	TermsLocale   string
	AcceptedIP    string
	UserAgent     string
}

type AcceptTermsInput struct {
	Accepted   bool
	Version    string
	Locale     string
	AcceptedIP string
	UserAgent  string
}

type LoginInput struct {
	Email    string
	Password string
}

type GoogleAuthInput struct {
	Credential    string
	ClinicName    string
	Locale        string
	TermsAccepted bool
	TermsVersion  string
	AcceptedIP    string
	UserAgent     string
}

type UserView struct {
	ID        id.ID
	Email     string
	Name      string
	AvatarURL string
	Role      domain.Role
}

type WorkspaceView struct {
	ID   id.ID
	Name string
	Kind domain.Role
}

type AccountView struct {
	User      UserView
	Workspace WorkspaceView
	Terms     domain.TermsStatus
}

type Tokens struct {
	Access    string
	Refresh   string
	ExpiresIn int
}

type AuthResult struct {
	Account AccountView
	Tokens  Tokens
}

type Service struct {
	visible    WorkspaceReader
	lookup     AccountLookup
	sessions   SessionReader
	tx         TxRunner
	hasher     PasswordHasher
	access     AccessIssuer
	clock      clock.Clock
	refreshTTL time.Duration
	dummyHash  string
	profiles    ProfileProvisioner
	gate        UserGate
	google      GoogleTokenVerifier
	clinicNames ClinicNameChecker
	staff       StaffStore
	tokens      TokenCacheInvalidator
}

// WithStaffStore configures clinic staff persistence. If unset, the service
// falls back to type-asserting the AccountLookup store when it implements StaffStore.
func (s *Service) WithStaffStore(st StaffStore) *Service {
	s.staff = st
	return s
}

// WithTokenInvalidator evicts cached auth verdicts when a staff account is disabled or deleted.
func (s *Service) WithTokenInvalidator(inv TokenCacheInvalidator) *Service {
	s.tokens = inv
	return s
}

// WithUserGate lets admins suspend accounts: suspended users cannot log in or refresh.
func (s *Service) WithUserGate(g UserGate) *Service {
	s.gate = g
	return s
}

// WithGoogleVerifier enables Sign in with Google (GIS) ID token verification.
func (s *Service) WithGoogleVerifier(v GoogleTokenVerifier) *Service {
	s.google = v
	return s
}

// WithClinicNameChecker enforces clinic name uniqueness across registration and Google sign-in.
func (s *Service) WithClinicNameChecker(c ClinicNameChecker) *Service {
	s.clinicNames = c
	return s
}

func (s *Service) ensureClinicNameAvailable(ctx context.Context, excludeWorkspaceID id.ID, name string) error {
	checker := s.clinicNames
	if checker == nil {
		if c, ok := s.lookup.(ClinicNameChecker); ok {
			checker = c
		}
	}
	if checker == nil || strings.TrimSpace(name) == "" {
		return nil
	}
	taken, err := checker.IsClinicNameTaken(ctx, excludeWorkspaceID, name)
	if err != nil {
		return fmt.Errorf("identity check clinic name: %w", err)
	}
	if taken {
		return errx.New("clinic_name_taken", "this clinic name is already registered", errx.ErrConflict)
	}
	return nil
}

func (s *Service) ensureNotDisabled(ctx context.Context, userID id.ID) error {
	if s.gate == nil {
		return nil
	}
	disabled, err := s.gate.IsUserDisabled(ctx, userID)
	if err != nil {
		return err
	}
	if disabled {
		return errx.New("account_disabled", "this account has been suspended; contact support", errx.ErrForbidden)
	}
	return nil
}

func NewService(
	visible WorkspaceReader,
	lookup AccountLookup,
	sessions SessionReader,
	tx TxRunner,
	hasher PasswordHasher,
	access AccessIssuer,
	clk clock.Clock,
	refreshTTL time.Duration,
	profiles ProfileProvisioner,
) (*Service, error) {
	if clk == nil {
		clk = clock.System{}
	}
	if refreshTTL <= 0 {
		refreshTTL = 7 * 24 * time.Hour
	}
	dummy, err := hasher.Hash(dummyPassword)
	if err != nil {
		return nil, err
	}
	return &Service{
		visible:    visible,
		lookup:     lookup,
		sessions:   sessions,
		tx:         tx,
		hasher:     hasher,
		access:     access,
		clock:      clk,
		refreshTTL: refreshTTL,
		dummyHash:  dummy,
		profiles:   profiles,
	}, nil
}

func (s *Service) CurrentTerms(locale string) domain.TermsDocument {
	return domain.CurrentTerms(locale)
}

func (s *Service) Register(ctx context.Context, in RegisterInput) (AuthResult, error) {
	role, err := domain.ParseRole(in.Role)
	if err != nil {
		return AuthResult{}, err
	}
	name, err := domain.NormalizeName(in.Name)
	if err != nil {
		return AuthResult{}, err
	}
	email, err := domain.NormalizeEmail(in.Email)
	if err != nil {
		return AuthResult{}, err
	}
	if err := domain.ValidatePassword(in.Password); err != nil {
		return AuthResult{}, err
	}
	termsDoc, err := domain.ValidateTermsAcceptance(in.TermsAccepted, in.TermsVersion, in.TermsLocale)
	if err != nil {
		return AuthResult{}, err
	}

	if _, err := s.lookup.FindByEmail(ctx, email); err == nil {
		return AuthResult{}, errx.New("email_taken", "email already registered", errx.ErrConflict)
	} else if !errors.Is(err, errx.ErrNotFound) {
		return AuthResult{}, fmt.Errorf("identity register: lookup email: %w", err)
	}
	if err := s.ensureClinicNameAvailable(ctx, id.ID{}, name); err != nil {
		return AuthResult{}, err
	}

	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity register: hash password: %w", err)
	}

	now := s.clock.Now()
	userID, workspaceID := id.New(), id.New()
	account := domain.Account{
		User: domain.User{
			ID:           userID,
			Email:        email,
			PasswordHash: hash,
			CreatedAt:    now,
		},
		Workspace: domain.Workspace{
			ID:          workspaceID,
			OwnerUserID: userID,
			Name:        name,
			Kind:        role,
			CreatedAt:   now,
		},
		Role: role,
	}
	termsAcc := domain.TermsAcceptance{
		ID:          id.New(),
		UserID:      userID,
		WorkspaceID: workspaceID,
		Version:     termsDoc.Version,
		Locale:      termsDoc.Locale,
		SHA256:      termsDoc.SHA256,
		AcceptedIP:  strings.TrimSpace(in.AcceptedIP),
		UserAgent:   truncateRunes(in.UserAgent, 512),
		AcceptedAt:  now,
	}
	session, rawRefresh, err := s.newSession(userID, workspaceID, role, id.New(), now)
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity register: new session: %w", err)
	}

	if err := validateClinicProfile(role, in.Clinic); err != nil {
		return AuthResult{}, err
	}

	err = s.tx.WithinTx(ctx, func(ctx context.Context, tx WriteTx) error {
		if err := tx.CreateAccount(ctx, account); err != nil {
			return fmt.Errorf("identity register: create account: %w", err)
		}
		if err := tx.RecordTermsAcceptance(ctx, termsAcc); err != nil {
			return fmt.Errorf("identity register: record terms acceptance: %w", err)
		}
		if err := tx.SaveSession(ctx, session); err != nil {
			return fmt.Errorf("identity register: save session: %w", err)
		}
		return nil
	})
	if err != nil {
		return AuthResult{}, err
	}
	if err := s.provisionProfile(ctx, workspaceID, name, role, in.Clinic); err != nil {
		return AuthResult{}, fmt.Errorf("identity register: provision profile: %w", err)
	}
	termsStatus := domain.TermsStatus{
		AcceptedVersion:   termsAcc.Version,
		AcceptedAt:        &termsAcc.AcceptedAt,
		CurrentVersion:    domain.CurrentTermsVersion,
		NeedsReacceptance: false,
	}
	out, err := s.issue(account, termsStatus, rawRefresh, now)
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity register: issue token: %w", err)
	}
	return out, nil
}

func (s *Service) AcceptTerms(ctx context.Context, in AcceptTermsInput) (domain.TermsStatus, error) {
	workspaceID, err := workspaceFromCtx(ctx)
	if err != nil {
		return domain.TermsStatus{}, err
	}
	account, err := s.findActorAccount(ctx, workspaceID)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return domain.TermsStatus{}, errx.ErrUnauthenticated
		}
		return domain.TermsStatus{}, fmt.Errorf("identity accept terms: find account: %w", err)
	}
	termsDoc, err := domain.ValidateTermsAcceptance(in.Accepted, in.Version, in.Locale)
	if err != nil {
		return domain.TermsStatus{}, err
	}

	now := s.clock.Now()
	acc := domain.TermsAcceptance{
		ID:          id.New(),
		UserID:      account.User.ID,
		WorkspaceID: account.Workspace.ID,
		Version:     termsDoc.Version,
		Locale:      termsDoc.Locale,
		SHA256:      termsDoc.SHA256,
		AcceptedIP:  strings.TrimSpace(in.AcceptedIP),
		UserAgent:   truncateRunes(in.UserAgent, 512),
		AcceptedAt:  now,
	}
	if err := s.tx.WithinTx(ctx, func(ctx context.Context, tx WriteTx) error {
		return tx.RecordTermsAcceptance(ctx, acc)
	}); err != nil {
		return domain.TermsStatus{}, fmt.Errorf("identity accept terms: save: %w", err)
	}
	return s.termsStatusFor(ctx, account.User.ID)
}

func validateClinicProfile(role domain.Role, in ClinicProfile) error {
	if role != domain.RoleClinic {
		return nil
	}
	if strings.TrimSpace(in.Slogan) == "" {
		return errx.New("clinic_slogan_required", "clinic slogan is required for the PDF cover", errx.ErrInvalid)
	}
	if strings.TrimSpace(in.Phone) == "" {
		return errx.New("clinic_phone_required", "clinic phone is required for the PDF contact page", errx.ErrInvalid)
	}
	if strings.TrimSpace(in.Email) == "" {
		return errx.New("clinic_email_required", "clinic email is required for the PDF contact page", errx.ErrInvalid)
	}
	if strings.TrimSpace(in.Address) == "" {
		return errx.New("clinic_address_required", "clinic address is required for the PDF contact page", errx.ErrInvalid)
	}
	if strings.TrimSpace(in.Hours) == "" {
		return errx.New("clinic_hours_required", "clinic hours are required for the PDF contact page", errx.ErrInvalid)
	}
	if strings.TrimSpace(in.SignerName) == "" {
		return errx.New("clinic_signer_required", "welcome letter signer is required", errx.ErrInvalid)
	}
	return nil
}

func (s *Service) provisionProfile(ctx context.Context, workspaceID id.ID, name string, role domain.Role, in ClinicProfile) error {
	if err := validateClinicProfile(role, in); err != nil {
		return err
	}
	if s.profiles == nil {
		return nil
	}
	profile := in
	profile.Name = name
	profile.RequireBrand = role == domain.RoleClinic
	provisionCtx := ctxkey.WithClinicID(ctx, workspaceID.String())
	return s.profiles.Provision(provisionCtx, workspaceID, profile)
}

func (s *Service) Login(ctx context.Context, in LoginInput) (AuthResult, error) {
	email, err := domain.NormalizeEmail(in.Email)
	if err != nil {
		return AuthResult{}, err
	}

	account, err := s.lookup.FindByEmail(ctx, email)
	if err != nil {
		_ = s.hasher.Verify(s.dummyHash, in.Password)
		if errors.Is(err, errx.ErrNotFound) {
			return AuthResult{}, errx.ErrUnauthenticated
		}
		return AuthResult{}, fmt.Errorf("identity login: lookup email: %w", err)
	}
	if err := s.hasher.Verify(account.User.PasswordHash, in.Password); err != nil {
		return AuthResult{}, errx.ErrUnauthenticated
	}
	if err := s.ensureNotDisabled(ctx, account.User.ID); err != nil {
		return AuthResult{}, err
	}

	now := s.clock.Now()
	session, rawRefresh, err := s.newSession(account.User.ID, account.Workspace.ID, account.Role, id.New(), now)
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity login: new session: %w", err)
	}
	err = s.tx.WithinTx(ctx, func(ctx context.Context, tx WriteTx) error {
		if err := tx.SaveSession(ctx, session); err != nil {
			return fmt.Errorf("identity login: save session: %w", err)
		}
		return nil
	})
	if err != nil {
		return AuthResult{}, err
	}
	termsStatus, err := s.termsStatusFor(ctx, account.User.ID)
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity login: terms status: %w", err)
	}
	out, err := s.issue(account, termsStatus, rawRefresh, now)
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity login: issue token: %w", err)
	}
	return out, nil
}

// GoogleAuth verifies a Google Identity Services JWT credential, signs in the
// matching user or provisions a new clinic workspace on first sign-in, and
// issues an application session.
func (s *Service) GoogleAuth(ctx context.Context, in GoogleAuthInput) (AuthResult, error) {
	if s.google == nil {
		return AuthResult{}, errx.New("google_auth_disabled", "Google sign-in is not configured", errx.ErrInvalid)
	}
	claims, err := s.google.Verify(ctx, in.Credential)
	if err != nil {
		return AuthResult{}, err
	}
	email, err := domain.NormalizeEmail(claims.Email)
	if err != nil {
		return AuthResult{}, err
	}

	now := s.clock.Now()
	account, err := s.lookup.FindByEmail(ctx, email)
	if err == nil {
		if account.Role == domain.RoleAdmin {
			return AuthResult{}, errx.New("google_auth_forbidden", "admin accounts must sign in with password", errx.ErrForbidden)
		}
		if account.User.GoogleSub != "" && claims.Subject != "" && account.User.GoogleSub != claims.Subject {
			return AuthResult{}, errx.New("google_sub_mismatch", "account is already linked to a different Google account", errx.ErrUnauthenticated)
		}
		if err := s.ensureNotDisabled(ctx, account.User.ID); err != nil {
			return AuthResult{}, err
		}
		if strings.TrimSpace(in.ClinicName) != "" {
			normalized, err := domain.NormalizeName(in.ClinicName)
			if err != nil {
				return AuthResult{}, err
			}
			if err := s.ensureClinicNameAvailable(ctx, account.Workspace.ID, normalized); err != nil {
				return AuthResult{}, err
			}
		}
		session, rawRefresh, err := s.newSession(account.User.ID, account.Workspace.ID, account.Role, id.New(), now)
		if err != nil {
			return AuthResult{}, fmt.Errorf("identity google auth: new session: %w", err)
		}
		err = s.tx.WithinTx(ctx, func(ctx context.Context, tx WriteTx) error {
			if err := tx.SaveGoogleProfile(ctx, account.User.ID, claims.Subject, claims.Name, claims.Picture); err != nil {
				return fmt.Errorf("identity google auth: save profile: %w", err)
			}
			if err := tx.SaveSession(ctx, session); err != nil {
				return fmt.Errorf("identity google auth: save session: %w", err)
			}
			return nil
		})
		if err != nil {
			return AuthResult{}, err
		}
		if claims.Name != "" {
			account.User.Name = claims.Name
		}
		if claims.Picture != "" {
			account.User.AvatarURL = claims.Picture
		}
		termsStatus, err := s.termsStatusFor(ctx, account.User.ID)
		if err != nil {
			return AuthResult{}, fmt.Errorf("identity google auth: terms status: %w", err)
		}
		return s.issue(account, termsStatus, rawRefresh, now)
	}
	if !errors.Is(err, errx.ErrNotFound) {
		return AuthResult{}, fmt.Errorf("identity google auth: lookup email: %w", err)
	}

	// New user: provision clinic workspace + default settings + welcome credits.
	var workspaceName string
	if strings.TrimSpace(in.ClinicName) != "" {
		normalized, err := domain.NormalizeName(in.ClinicName)
		if err != nil {
			return AuthResult{}, err
		}
		if err := s.ensureClinicNameAvailable(ctx, id.ID{}, normalized); err != nil {
			return AuthResult{}, err
		}
		workspaceName = normalized
	} else {
		workspaceName = deriveGoogleWorkspaceName(claims.Name, email)
		if err := s.ensureClinicNameAvailable(ctx, id.ID{}, workspaceName); err != nil {
			if errors.Is(err, errx.ErrConflict) {
				workspaceName = "Clinic Workspace"
				if err2 := s.ensureClinicNameAvailable(ctx, id.ID{}, workspaceName); err2 != nil {
					if errors.Is(err2, errx.ErrConflict) {
						workspaceName = "Clinic Workspace " + id.New().String()[20:]
					} else {
						return AuthResult{}, err2
					}
				}
			} else {
				return AuthResult{}, err
			}
		}
	}
	randomSecret, _, err := domain.NewRefreshSecret()
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity google auth: random secret: %w", err)
	}
	passwordHash, err := s.hasher.Hash(randomSecret)
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity google auth: hash password: %w", err)
	}

	userID, workspaceID := id.New(), id.New()
	role := domain.RoleClinic
	account = domain.Account{
		User: domain.User{
			ID:           userID,
			Email:        email,
			Name:         claims.Name,
			AvatarURL:    claims.Picture,
			GoogleSub:    claims.Subject,
			PasswordHash: passwordHash,
			CreatedAt:    now,
		},
		Workspace: domain.Workspace{
			ID:          workspaceID,
			OwnerUserID: userID,
			Name:        workspaceName,
			Kind:        role,
			CreatedAt:   now,
		},
		Role: role,
	}

	var termsAcc *domain.TermsAcceptance
	termsStatus := domain.TermsStatus{
		CurrentVersion:    domain.CurrentTermsVersion,
		NeedsReacceptance: true,
	}
	if in.TermsAccepted && strings.TrimSpace(in.TermsVersion) != "" {
		if termsDoc, tErr := domain.ValidateTermsAcceptance(true, in.TermsVersion, in.Locale); tErr == nil {
			acc := domain.TermsAcceptance{
				ID:          id.New(),
				UserID:      userID,
				WorkspaceID: workspaceID,
				Version:     termsDoc.Version,
				Locale:      termsDoc.Locale,
				SHA256:      termsDoc.SHA256,
				AcceptedIP:  strings.TrimSpace(in.AcceptedIP),
				UserAgent:   truncateRunes(in.UserAgent, 512),
				AcceptedAt:  now,
			}
			termsAcc = &acc
			termsStatus = domain.TermsStatus{
				AcceptedVersion:   acc.Version,
				AcceptedAt:        &acc.AcceptedAt,
				CurrentVersion:    domain.CurrentTermsVersion,
				NeedsReacceptance: false,
			}
		}
	}

	session, rawRefresh, err := s.newSession(userID, workspaceID, role, id.New(), now)
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity google auth: new session: %w", err)
	}

	err = s.tx.WithinTx(ctx, func(ctx context.Context, tx WriteTx) error {
		if err := tx.CreateAccount(ctx, account); err != nil {
			return fmt.Errorf("identity google auth: create account: %w", err)
		}
		if err := tx.SaveGoogleProfile(ctx, userID, claims.Subject, claims.Name, claims.Picture); err != nil {
			return fmt.Errorf("identity google auth: save profile: %w", err)
		}
		if termsAcc != nil {
			if err := tx.RecordTermsAcceptance(ctx, *termsAcc); err != nil {
				return fmt.Errorf("identity google auth: record terms: %w", err)
			}
		}
		if err := tx.SaveSession(ctx, session); err != nil {
			return fmt.Errorf("identity google auth: save session: %w", err)
		}
		return nil
	})
	if err != nil {
		return AuthResult{}, err
	}

	if s.profiles != nil {
		loc := strings.ToLower(strings.TrimSpace(in.Locale))
		if loc != "tr" && loc != "en" && loc != "ar" && loc != "ru" {
			loc = "tr"
		}
		curr := "USD"
		if loc == "tr" {
			curr = "TRY"
		}
		signerName := strings.TrimSpace(claims.Name)
		if signerName == "" {
			signerName = workspaceName
		}
		profile := ClinicProfile{
			Name:         workspaceName,
			Slogan:       workspaceName + " · Digital Treatment Planning",
			Email:        email,
			SignerName:   signerName,
			Locale:       loc,
			Currency:     curr,
			RequireBrand: false,
		}
		provisionCtx := ctxkey.WithClinicID(ctx, workspaceID.String())
		if err := s.profiles.Provision(provisionCtx, workspaceID, profile); err != nil {
			return AuthResult{}, fmt.Errorf("identity google auth: provision profile: %w", err)
		}
	}

	out, err := s.issue(account, termsStatus, rawRefresh, now)
	if err != nil {
		return AuthResult{}, fmt.Errorf("identity google auth: issue token: %w", err)
	}
	return out, nil
}

func deriveGoogleWorkspaceName(name, email string) string {
	if normalized, err := domain.NormalizeName(name); err == nil {
		return normalized
	}
	local := strings.Split(email, "@")[0]
	local = strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(local)
	if normalized, err := domain.NormalizeName(local); err == nil {
		return normalized
	}
	return "Clinic Workspace"
}

func (s *Service) Refresh(ctx context.Context, rawRefresh string) (AuthResult, error) {
	if rawRefresh == "" {
		return AuthResult{}, errx.ErrUnauthenticated
	}
	now := s.clock.Now()
	sess, err := s.sessions.GetByRefreshHash(ctx, domain.HashRefresh(rawRefresh))
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return AuthResult{}, errx.ErrUnauthenticated
		}
		return AuthResult{}, err
	}

	if err := sess.Usable(now); err != nil {
		if errors.Is(err, domain.ErrRefreshReused) {
			_ = s.tx.WithinTx(ctx, func(ctx context.Context, tx WriteTx) error {
				return tx.RevokeFamily(ctx, sess.FamilyID, now)
			})
		}
		return AuthResult{}, errx.ErrUnauthenticated
	}

	if err := s.ensureNotDisabled(ctx, sess.UserID); err != nil {
		return AuthResult{}, errx.ErrUnauthenticated
	}

	next, raw, err := s.newSession(sess.UserID, sess.ClinicID, sess.Role, sess.FamilyID, now)
	if err != nil {
		return AuthResult{}, err
	}
	var reusedRace bool
	err = s.tx.WithinTx(ctx, func(ctx context.Context, tx WriteTx) error {
		if err := tx.MarkReused(ctx, sess.ID, now); err != nil {
			if errors.Is(err, domain.ErrRefreshReused) {
				reusedRace = true
			}
			return err
		}
		return tx.SaveSession(ctx, next)
	})
	if err != nil {
		if reusedRace {
			_ = s.tx.WithinTx(ctx, func(ctx context.Context, tx WriteTx) error {
				return tx.RevokeFamily(ctx, sess.FamilyID, now)
			})
			return AuthResult{}, errx.ErrUnauthenticated
		}
		return AuthResult{}, err
	}

	account, err := s.lookup.FindByUserAndWorkspace(ctx, sess.UserID, sess.ClinicID)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return AuthResult{}, errx.ErrUnauthenticated
		}
		return AuthResult{}, err
	}
	termsStatus, err := s.termsStatusFor(ctx, account.User.ID)
	if err != nil {
		return AuthResult{}, err
	}
	return s.issue(account, termsStatus, raw, now)
}

func (s *Service) Logout(ctx context.Context, rawRefresh string) error {
	if rawRefresh == "" {
		return nil
	}
	sess, err := s.sessions.GetByRefreshHash(ctx, domain.HashRefresh(rawRefresh))
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return nil
		}
		return err
	}
	return s.tx.WithinTx(ctx, func(ctx context.Context, tx WriteTx) error {
		return tx.RevokeFamily(ctx, sess.FamilyID, s.clock.Now())
	})
}

func (s *Service) Me(ctx context.Context) (AccountView, error) {
	workspaceID, err := workspaceFromCtx(ctx)
	if err != nil {
		return AccountView{}, err
	}
	return s.GetWorkspace(ctx, workspaceID)
}

func (s *Service) GetWorkspace(ctx context.Context, requested id.ID) (AccountView, error) {
	actor, err := workspaceFromCtx(ctx)
	if err != nil {
		return AccountView{}, err
	}
	if actor != requested {
		return AccountView{}, errx.ErrForbidden
	}
	if _, err := s.visible.GetVisible(ctx, requested); err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return AccountView{}, errx.ErrForbidden
		}
		return AccountView{}, err
	}
	account, err := s.findActorAccount(ctx, requested)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return AccountView{}, errx.ErrForbidden
		}
		return AccountView{}, err
	}
	termsStatus, err := s.termsStatusFor(ctx, account.User.ID)
	if err != nil {
		return AccountView{}, err
	}
	return viewOf(account, termsStatus), nil
}

func (s *Service) newSession(userID, workspaceID id.ID, role domain.Role, familyID id.ID, now time.Time) (domain.Session, string, error) {
	raw, hash, err := domain.NewRefreshSecret()
	if err != nil {
		return domain.Session{}, "", err
	}
	if familyID.IsZero() {
		familyID = id.New()
	}
	return domain.Session{
		ID:          id.New(),
		UserID:      userID,
		ClinicID:    workspaceID,
		Role:        role,
		RefreshHash: hash,
		FamilyID:    familyID,
		ExpiresAt:   now.Add(s.refreshTTL),
		CreatedAt:   now,
	}, raw, nil
}

func (s *Service) issue(account domain.Account, terms domain.TermsStatus, rawRefresh string, now time.Time) (AuthResult, error) {
	access, ttl, err := s.access.Issue(account.User.ID, account.Workspace.ID, account.Role, now)
	if err != nil {
		return AuthResult{}, err
	}
	return AuthResult{
		Account: viewOf(account, terms),
		Tokens: Tokens{
			Access:    access,
			Refresh:   rawRefresh,
			ExpiresIn: int(ttl / time.Second),
		},
	}, nil
}

func (s *Service) termsStatusFor(ctx context.Context, userID id.ID) (domain.TermsStatus, error) {
	acc, err := s.lookup.GetLatestTermsAcceptance(ctx, userID)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return domain.TermsStatus{
				CurrentVersion:    domain.CurrentTermsVersion,
				NeedsReacceptance: true,
			}, nil
		}
		return domain.TermsStatus{}, err
	}
	acceptedAt := acc.AcceptedAt
	return domain.TermsStatus{
		AcceptedVersion:   acc.Version,
		AcceptedAt:        &acceptedAt,
		CurrentVersion:    domain.CurrentTermsVersion,
		NeedsReacceptance: acc.Version != domain.CurrentTermsVersion,
	}, nil
}

func viewOf(a domain.Account, terms domain.TermsStatus) AccountView {
	return AccountView{
		User: UserView{
			ID:        a.User.ID,
			Email:     a.User.Email,
			Name:      a.User.Name,
			AvatarURL: a.User.AvatarURL,
			Role:      a.Role,
		},
		Workspace: WorkspaceView{
			ID:   a.Workspace.ID,
			Name: a.Workspace.Name,
			Kind: a.Workspace.Kind,
		},
		Terms: terms,
	}
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func workspaceFromCtx(ctx context.Context) (id.ID, error) {
	raw := ctxkey.ClinicID(ctx)
	if raw == "" {
		return id.ID{}, errx.ErrUnauthenticated
	}
	parsed, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, errx.ErrUnauthenticated
	}
	return parsed, nil
}

func userFromCtx(ctx context.Context) (id.ID, error) {
	raw := ctxkey.UserID(ctx)
	if raw == "" {
		return id.ID{}, errx.ErrUnauthenticated
	}
	parsed, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, errx.ErrUnauthenticated
	}
	return parsed, nil
}

func (s *Service) findActorAccount(ctx context.Context, workspaceID id.ID) (domain.Account, error) {
	if rawUser := ctxkey.UserID(ctx); rawUser != "" {
		if uid, err := id.Parse(rawUser); err == nil && !uid.IsZero() {
			return s.lookup.FindByUserAndWorkspace(ctx, uid, workspaceID)
		}
	}
	return s.lookup.FindByWorkspaceID(ctx, workspaceID)
}

func (s *Service) staffStore() (StaffStore, error) {
	if s.staff != nil {
		return s.staff, nil
	}
	if st, ok := s.lookup.(StaffStore); ok {
		return st, nil
	}
	return nil, errx.New("staff_unsupported", "staff management is not configured", errx.ErrInvalid)
}

func (s *Service) requireClinicOwner(ctx context.Context) (userID id.ID, workspaceID id.ID, err error) {
	workspaceID, err = workspaceFromCtx(ctx)
	if err != nil {
		return id.ID{}, id.ID{}, err
	}
	userID, err = userFromCtx(ctx)
	if err != nil {
		return id.ID{}, id.ID{}, err
	}
	role := domain.Role(strings.ToLower(strings.TrimSpace(ctxkey.Role(ctx))))
	if role != domain.RoleClinic {
		return id.ID{}, id.ID{}, errx.New("owner_required", "only the clinic owner can manage staff", errx.ErrForbidden)
	}
	ws, err := s.visible.GetVisible(ctx, workspaceID)
	if err != nil {
		if errors.Is(err, errx.ErrNotFound) {
			return id.ID{}, id.ID{}, errx.ErrForbidden
		}
		return id.ID{}, id.ID{}, err
	}
	if !ws.OwnerUserID.IsZero() && ws.OwnerUserID != userID {
		return id.ID{}, id.ID{}, errx.New("owner_required", "only the clinic owner can manage staff", errx.ErrForbidden)
	}
	return userID, workspaceID, nil
}

// StaffListView is returned by ListStaff with current staff members and clinic quota.
type StaffListView struct {
	Members []domain.StaffMember
	Count   int
	Max     int
}

type CreateStaffInput struct {
	Name     string
	Email    string
	Password string
	Title    string
}

type UpdateStaffInput struct {
	Name     *string
	Title    *string
	Password *string
	Disabled *bool
}

func (s *Service) ListStaff(ctx context.Context) (StaffListView, error) {
	_, workspaceID, err := s.requireClinicOwner(ctx)
	if err != nil {
		return StaffListView{}, err
	}
	st, err := s.staffStore()
	if err != nil {
		return StaffListView{}, err
	}
	members, err := st.ListStaff(ctx, workspaceID)
	if err != nil {
		return StaffListView{}, fmt.Errorf("identity list staff: %w", err)
	}
	if members == nil {
		members = []domain.StaffMember{}
	}
	return StaffListView{
		Members: members,
		Count:   len(members),
		Max:     domain.MaxStaffPerClinic,
	}, nil
}

func (s *Service) CreateStaff(ctx context.Context, in CreateStaffInput) (domain.StaffMember, error) {
	ownerID, workspaceID, err := s.requireClinicOwner(ctx)
	if err != nil {
		return domain.StaffMember{}, err
	}
	st, err := s.staffStore()
	if err != nil {
		return domain.StaffMember{}, err
	}
	name, err := domain.NormalizeName(in.Name)
	if err != nil {
		return domain.StaffMember{}, err
	}
	email, err := domain.NormalizeEmail(in.Email)
	if err != nil {
		return domain.StaffMember{}, err
	}
	if err := domain.ValidatePassword(in.Password); err != nil {
		return domain.StaffMember{}, err
	}
	title, err := domain.NormalizeTitle(in.Title)
	if err != nil {
		return domain.StaffMember{}, err
	}

	if _, err := s.lookup.FindByEmail(ctx, email); err == nil {
		return domain.StaffMember{}, errx.New("email_taken", "email already registered", errx.ErrConflict)
	} else if !errors.Is(err, errx.ErrNotFound) {
		return domain.StaffMember{}, fmt.Errorf("identity create staff: lookup email: %w", err)
	}

	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return domain.StaffMember{}, fmt.Errorf("identity create staff: hash password: %w", err)
	}

	member, err := st.CreateStaff(ctx, StaffCreateParams{
		UserID:       id.New(),
		WorkspaceID:  workspaceID,
		CreatedBy:    ownerID,
		Email:        email,
		FullName:     name,
		Title:        title,
		PasswordHash: hash,
		MaxStaff:     domain.MaxStaffPerClinic,
		CreatedAt:    s.clock.Now(),
	})
	if err != nil {
		return domain.StaffMember{}, err
	}
	return member, nil
}

func (s *Service) UpdateStaff(ctx context.Context, staffUserID id.ID, in UpdateStaffInput) (domain.StaffMember, error) {
	ownerID, workspaceID, err := s.requireClinicOwner(ctx)
	if err != nil {
		return domain.StaffMember{}, err
	}
	if staffUserID.IsZero() || staffUserID == ownerID {
		return domain.StaffMember{}, errx.New("invalid_staff_id", "cannot modify clinic owner via staff endpoint", errx.ErrInvalid)
	}
	st, err := s.staffStore()
	if err != nil {
		return domain.StaffMember{}, err
	}

	params := StaffUpdateParams{
		Disabled:  in.Disabled,
		UpdatedAt: s.clock.Now(),
	}
	if in.Name != nil {
		n, err := domain.NormalizeName(*in.Name)
		if err != nil {
			return domain.StaffMember{}, err
		}
		params.FullName = &n
	}
	if in.Title != nil {
		t, err := domain.NormalizeTitle(*in.Title)
		if err != nil {
			return domain.StaffMember{}, err
		}
		params.Title = &t
	}
	if in.Password != nil && *in.Password != "" {
		if err := domain.ValidatePassword(*in.Password); err != nil {
			return domain.StaffMember{}, err
		}
		hash, err := s.hasher.Hash(*in.Password)
		if err != nil {
			return domain.StaffMember{}, fmt.Errorf("identity update staff: hash password: %w", err)
		}
		params.PasswordHash = &hash
	}

	member, err := st.UpdateStaff(ctx, workspaceID, staffUserID, params)
	if err != nil {
		return domain.StaffMember{}, err
	}
	if s.tokens != nil && in.Disabled != nil {
		s.tokens.Forget(staffUserID)
	}
	return member, nil
}

func (s *Service) DeleteStaff(ctx context.Context, staffUserID id.ID) error {
	ownerID, workspaceID, err := s.requireClinicOwner(ctx)
	if err != nil {
		return err
	}
	if staffUserID.IsZero() || staffUserID == ownerID {
		return errx.New("invalid_staff_id", "cannot delete clinic owner via staff endpoint", errx.ErrInvalid)
	}
	st, err := s.staffStore()
	if err != nil {
		return err
	}
	if err := st.DeleteStaff(ctx, workspaceID, staffUserID, s.clock.Now()); err != nil {
		return err
	}
	if s.tokens != nil {
		s.tokens.Forget(staffUserID)
	}
	return nil
}
