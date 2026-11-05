package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// RoleAdmin can manage every account, domain and user.
const RoleAdmin = 0

// RoleUser manages only permitted domains.
const RoleUser = 1

type User struct {
	ID          int64      `json:"id"`
	Username    string     `json:"username"`
	Role        int        `json:"role"`
	Status      int        `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

type Account struct {
	ID        int64             `json:"id"`
	Type      string            `json:"type"`
	Name      string            `json:"name"`
	Config    map[string]string `json:"config"`
	Remark    string            `json:"remark"`
	CreatedAt time.Time         `json:"created_at"`
}

type Domain struct {
	ID          int64     `json:"id"`
	AccountID   int64     `json:"account_id"`
	AccountName string    `json:"account_name"`
	AccountType string    `json:"account_type"`
	Name        string    `json:"name"`
	RemoteID    string    `json:"remote_id"`
	Remark      string    `json:"remark"`
	CreatedAt   time.Time `json:"created_at"`
}

type Permission struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Domain string `json:"domain"`
	Sub    string `json:"sub"`
}

type LogEntry struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Username  string    `json:"username"`
	Action    string    `json:"action"`
	Domain    string    `json:"domain"`
	Detail    string    `json:"detail"`
	IP        string    `json:"ip"`
	CreatedAt time.Time `json:"created_at"`
}

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func scanUser(row pgx.Row) (User, error) {
	var user User
	err := row.Scan(&user.ID, &user.Username, &user.Role, &user.Status, &user.CreatedAt, &user.LastLoginAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return user, ErrNotFound
	}
	return user, err
}

func normalizePage(page, size int) (int, int) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return page, size
}

func likePattern(keyword string) string {
	escaped := strings.ReplaceAll(strings.TrimSpace(keyword), `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, "%", `\%`)
	escaped = strings.ReplaceAll(escaped, "_", `\_`)
	return "%" + escaped + "%"
}

func (s *Store) CreateUser(ctx context.Context, username, passwordHash string, role int) (User, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, status)
		VALUES ($1, $2, $3, 1)
		RETURNING id, username, role, status, created_at, last_login_at`,
		username, passwordHash, role)
	return scanUser(row)
}

func (s *Store) GetUser(ctx context.Context, id int64) (User, error) {
	return scanUser(s.pool.QueryRow(ctx, `
		SELECT id, username, role, status, created_at, last_login_at
		FROM users WHERE id = $1`, id))
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (User, string, error) {
	var user User
	var hash string
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, role, status, created_at, last_login_at, password_hash
		FROM users WHERE lower(username) = lower($1)`, username).
		Scan(&user.ID, &user.Username, &user.Role, &user.Status, &user.CreatedAt, &user.LastLoginAt, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return user, "", ErrNotFound
	}
	return user, hash, err
}

func (s *Store) GetUserByAPIKey(ctx context.Context, apikey string) (User, error) {
	return scanUser(s.pool.QueryRow(ctx, `
		SELECT id, username, role, status, created_at, last_login_at
		FROM users WHERE apikey = $1 AND apikey <> ''`, apikey))
}

func (s *Store) ListUsers(ctx context.Context, keyword string, page, size int) ([]User, int, error) {
	page, size = normalizePage(page, size)
	pattern := likePattern(keyword)

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE username ILIKE $1`, pattern).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, username, role, status, created_at, last_login_at
		FROM users WHERE username ILIKE $1
		ORDER BY id
		LIMIT $2 OFFSET $3`, pattern, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	users := []User{}
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		users = append(users, user)
	}
	return users, total, rows.Err()
}

func (s *Store) UpdateUser(ctx context.Context, id int64, role, status int) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET role = $2, status = $3 WHERE id = $1`, id, role, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdatePassword(ctx context.Context, id int64, passwordHash string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, passwordHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetAPIKey(ctx context.Context, id int64, apikey string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET apikey = $2 WHERE id = $1`, id, apikey)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetAPIKey(ctx context.Context, id int64) (string, error) {
	var apikey string
	err := s.pool.QueryRow(ctx, `SELECT apikey FROM users WHERE id = $1`, id).Scan(&apikey)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return apikey, err
}

func (s *Store) TouchLogin(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET last_login_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var total int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&total)
	return total, err
}

func (s *Store) CountAdmins(ctx context.Context) (int, error) {
	var total int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = 0`).Scan(&total)
	return total, err
}

func (s *Store) CreateSession(ctx context.Context, id string, userID int64, ip, userAgent string, expires time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (id, user_id, ip, user_agent, expires_at)
		VALUES ($1, $2, $3, $4, $5)`, id, userID, ip, userAgent, expires)
	return err
}

func (s *Store) GetSessionUser(ctx context.Context, id string) (User, error) {
	user, err := scanUser(s.pool.QueryRow(ctx, `
		SELECT u.id, u.username, u.role, u.status, u.created_at, u.last_login_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = $1 AND s.expires_at > now() AND u.status = 1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return user, ErrNotFound
	}
	return user, err
}

func (s *Store) DeleteSession(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id)
	return err
}

func (s *Store) DeleteUserSessions(ctx context.Context, userID int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= now()`)
	return err
}

func (s *Store) CreateAccount(ctx context.Context, accountType, name, remark string, cfg map[string]string) (Account, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO accounts (type, name, config, remark)
		VALUES ($1, $2, $3, $4)
		RETURNING id, type, name, config, remark, created_at`,
		accountType, name, cfg, remark)
	return scanAccount(row)
}

func scanAccount(row pgx.Row) (Account, error) {
	var account Account
	err := row.Scan(&account.ID, &account.Type, &account.Name, &account.Config, &account.Remark, &account.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return account, ErrNotFound
	}
	return account, err
}

func (s *Store) GetAccount(ctx context.Context, id int64) (Account, error) {
	return scanAccount(s.pool.QueryRow(ctx, `
		SELECT id, type, name, config, remark, created_at FROM accounts WHERE id = $1`, id))
}

func (s *Store) ListAccounts(ctx context.Context, keyword string, page, size int) ([]Account, int, error) {
	page, size = normalizePage(page, size)
	pattern := likePattern(keyword)

	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM accounts WHERE name ILIKE $1 OR remark ILIKE $1`, pattern).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, type, name, config, remark, created_at
		FROM accounts WHERE name ILIKE $1 OR remark ILIKE $1
		ORDER BY id
		LIMIT $2 OFFSET $3`, pattern, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	accounts := []Account{}
	for rows.Next() {
		account, err := scanAccount(rows)
		if err != nil {
			return nil, 0, err
		}
		accounts = append(accounts, account)
	}
	return accounts, total, rows.Err()
}

func (s *Store) UpdateAccount(ctx context.Context, id int64, name, remark string, cfg map[string]string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE accounts SET name = $2, config = $3, remark = $4 WHERE id = $1`,
		id, name, cfg, remark)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteAccount(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM accounts WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CountAccounts(ctx context.Context) (int, error) {
	var total int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM accounts`).Scan(&total)
	return total, err
}

func (s *Store) CreateDomain(ctx context.Context, accountID int64, name, remoteID, remark string) (Domain, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO domains (account_id, name, remote_id, remark)
		VALUES ($1, $2, $3, $4)
		RETURNING id, account_id, name, remote_id, remark, created_at`,
		accountID, name, remoteID, remark)
	domain, err := scanDomain(row)
	return domain, err
}

func scanDomain(row pgx.Row) (Domain, error) {
	var domain Domain
	err := row.Scan(&domain.ID, &domain.AccountID, &domain.Name, &domain.RemoteID, &domain.Remark, &domain.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain, ErrNotFound
	}
	return domain, err
}

const domainSelect = `
	SELECT d.id, d.account_id, a.name, a.type, d.name, d.remote_id, d.remark, d.created_at
	FROM domains d JOIN accounts a ON a.id = d.account_id`

func (s *Store) GetDomain(ctx context.Context, id int64) (Domain, error) {
	domain, err := scanDomainFull(s.pool.QueryRow(ctx, domainSelect+` WHERE d.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain, ErrNotFound
	}
	return domain, err
}

func (s *Store) GetDomainByName(ctx context.Context, name string) (Domain, error) {
	domain, err := scanDomainFull(s.pool.QueryRow(ctx, domainSelect+` WHERE d.name = $1 ORDER BY d.id LIMIT 1`, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain, ErrNotFound
	}
	return domain, err
}

func scanDomainFull(row pgx.Row) (Domain, error) {
	var domain Domain
	err := row.Scan(&domain.ID, &domain.AccountID, &domain.AccountName, &domain.AccountType,
		&domain.Name, &domain.RemoteID, &domain.Remark, &domain.CreatedAt)
	return domain, err
}

func (s *Store) ListDomains(ctx context.Context, userID int64, admin bool, keyword string, page, size int) ([]Domain, int, error) {
	page, size = normalizePage(page, size)
	pattern := likePattern(keyword)

	where := ` WHERE (d.name ILIKE $1 OR d.remark ILIKE $1)`
	args := []any{pattern}
	if !admin {
		where += ` AND d.name IN (SELECT domain FROM permissions WHERE user_id = $2)`
		args = append(args, userID)
	}

	var total int
	countQuery := `SELECT count(*) FROM domains d` + where
	if err := s.pool.QueryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := domainSelect + where + fmt.Sprintf(` ORDER BY d.id LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2)
	args = append(args, size, (page-1)*size)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	domains := []Domain{}
	for rows.Next() {
		domain, err := scanDomainFull(rows)
		if err != nil {
			return nil, 0, err
		}
		domains = append(domains, domain)
	}
	return domains, total, rows.Err()
}

func (s *Store) DeleteDomain(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM domains WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListDomainNamesByAccount(ctx context.Context, accountID int64) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT name FROM domains WHERE account_id = $1`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	names := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names[name] = true
	}
	return names, rows.Err()
}

func (s *Store) ListAllDomains(ctx context.Context) ([]Domain, error) {
	rows, err := s.pool.Query(ctx, domainSelect+` ORDER BY d.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	domains := []Domain{}
	for rows.Next() {
		domain, err := scanDomainFull(rows)
		if err != nil {
			return nil, err
		}
		domains = append(domains, domain)
	}
	return domains, rows.Err()
}

func (s *Store) CountDomains(ctx context.Context, userID int64, admin bool) (int, error) {
	var total int
	var err error
	if admin {
		err = s.pool.QueryRow(ctx, `SELECT count(*) FROM domains`).Scan(&total)
	} else {
		err = s.pool.QueryRow(ctx, `
			SELECT count(DISTINCT domain) FROM permissions WHERE user_id = $1`, userID).Scan(&total)
	}
	return total, err
}

func (s *Store) ListPermissions(ctx context.Context, userID int64) ([]Permission, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, user_id, domain, sub FROM permissions
		WHERE user_id = $1 ORDER BY domain, sub`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	permissions := []Permission{}
	for rows.Next() {
		var permission Permission
		if err := rows.Scan(&permission.ID, &permission.UserID, &permission.Domain, &permission.Sub); err != nil {
			return nil, err
		}
		permissions = append(permissions, permission)
	}
	return permissions, rows.Err()
}

func (s *Store) ReplacePermissions(ctx context.Context, userID int64, permissions []Permission) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM permissions WHERE user_id = $1`, userID); err != nil {
		return err
	}
	for _, permission := range permissions {
		if _, err := tx.Exec(ctx, `
			INSERT INTO permissions (user_id, domain, sub) VALUES ($1, $2, $3)
			ON CONFLICT (user_id, domain, sub) DO NOTHING`,
			userID, permission.Domain, permission.Sub); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// AccessScope describes which records a user may manage for a domain.
type AccessScope struct {
	Allowed bool
	// Sub is empty for full-domain access, otherwise the permitted subdomain.
	Sub string
}

func (s *Store) DomainScope(ctx context.Context, user User, domain string) (AccessScope, error) {
	if user.Role == RoleAdmin {
		return AccessScope{Allowed: true}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT sub FROM permissions WHERE user_id = $1 AND domain = $2`, user.ID, domain)
	if err != nil {
		return AccessScope{}, err
	}
	defer rows.Close()

	scope := AccessScope{}
	for rows.Next() {
		var sub string
		if err := rows.Scan(&sub); err != nil {
			return AccessScope{}, err
		}
		scope.Allowed = true
		if sub == "" {
			scope.Sub = ""
			return scope, nil
		}
		if scope.Sub == "" {
			scope.Sub = sub
		}
	}
	return scope, rows.Err()
}

func (s *Store) AddLog(ctx context.Context, user User, action, domain, detail, ip string) {
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO logs (user_id, username, action, domain, detail, ip)
		VALUES ($1, $2, $3, $4, $5, $6)`, user.ID, user.Username, action, domain, detail, ip)
}

func (s *Store) ListLogs(ctx context.Context, userID int64, admin bool, keyword string, page, size int) ([]LogEntry, int, error) {
	page, size = normalizePage(page, size)
	pattern := likePattern(keyword)

	where := ` WHERE (action ILIKE $1 OR domain ILIKE $1 OR username ILIKE $1 OR detail ILIKE $1)`
	args := []any{pattern}
	if !admin {
		where += ` AND user_id = $2`
		args = append(args, userID)
	}

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM logs`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := `SELECT id, user_id, username, action, domain, detail, ip, created_at FROM logs` + where +
		fmt.Sprintf(` ORDER BY id DESC LIMIT $%d OFFSET $%d`, len(args)+1, len(args)+2)
	args = append(args, size, (page-1)*size)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	logs := []LogEntry{}
	for rows.Next() {
		var entry LogEntry
		if err := rows.Scan(&entry.ID, &entry.UserID, &entry.Username, &entry.Action,
			&entry.Domain, &entry.Detail, &entry.IP, &entry.CreatedAt); err != nil {
			return nil, 0, err
		}
		logs = append(logs, entry)
	}
	return logs, total, rows.Err()
}

func (s *Store) CountLogsToday(ctx context.Context, userID int64, admin bool) (int, error) {
	var total int
	var err error
	if admin {
		err = s.pool.QueryRow(ctx, `SELECT count(*) FROM logs WHERE created_at >= current_date`).Scan(&total)
	} else {
		err = s.pool.QueryRow(ctx, `
			SELECT count(*) FROM logs WHERE created_at >= current_date AND user_id = $1`, userID).Scan(&total)
	}
	return total, err
}
