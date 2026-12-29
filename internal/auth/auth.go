package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"sync"
	"time"
)

const SessionCookieName = "connpulse_session"

type session struct {
	user      string
	expiresAt time.Time
}

type failRecord struct {
	count   int
	resetAt time.Time
}

// Manager 负责管理员登录校验、Session 管理与防爆破限流
type Manager struct {
	userHash     [32]byte
	passHash     [32]byte
	sessionTTL   time.Duration
	cookieSecure bool

	mu       sync.RWMutex
	sessions map[string]session

	failMu sync.Mutex
	fails  map[string]failRecord
}

// New 创建鉴权管理器
func New(user, pass string, ttl time.Duration, cookieSecure bool) *Manager {
	m := &Manager{
		userHash:     sha256.Sum256([]byte(user)),
		passHash:     sha256.Sum256([]byte(pass)),
		sessionTTL:   ttl,
		cookieSecure: cookieSecure,
		sessions:     make(map[string]session),
		fails:        make(map[string]failRecord),
	}
	return m
}

// VerifyCredentials 常量时间校验用户名和密码
func (m *Manager) VerifyCredentials(user, pass string) bool {
	uHash := sha256.Sum256([]byte(user))
	pHash := sha256.Sum256([]byte(pass))
	uOK := subtle.ConstantTimeCompare(m.userHash[:], uHash[:]) == 1
	pOK := subtle.ConstantTimeCompare(m.passHash[:], pHash[:]) == 1
	return uOK && pOK
}

// AllowAttempt 检查某个来源 IP 是否被登录失败限流（5 分钟内最多 10 次失败）
func (m *Manager) AllowAttempt(clientIP string) bool {
	m.failMu.Lock()
	defer m.failMu.Unlock()

	rec, ok := m.fails[clientIP]
	if !ok {
		return true
	}
	if time.Now().After(rec.resetAt) {
		delete(m.fails, clientIP)
		return true
	}
	return rec.count < 10
}

// RecordFailure 记录一次登录失败
func (m *Manager) RecordFailure(clientIP string) {
	m.failMu.Lock()
	defer m.failMu.Unlock()

	now := time.Now()
	rec, ok := m.fails[clientIP]
	if !ok || now.After(rec.resetAt) {
		m.fails[clientIP] = failRecord{count: 1, resetAt: now.Add(5 * time.Minute)}
		return
	}
	rec.count++
	m.fails[clientIP] = rec
}

// ClearFailures 登录成功后清除失败计数
func (m *Manager) ClearFailures(clientIP string) {
	m.failMu.Lock()
	delete(m.fails, clientIP)
	m.failMu.Unlock()
}

// CreateSession 创建新会话并写入 HttpOnly Cookie
func (m *Manager) CreateSession(w http.ResponseWriter, user string) error {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	exp := time.Now().Add(m.sessionTTL)

	m.mu.Lock()
	m.sessions[token] = session{user: user, expiresAt: exp}
	m.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  exp,
		MaxAge:   int(m.sessionTTL.Seconds()),
	})
	return nil
}

// DestroySession 销毁当前会话并清除 Cookie
func (m *Manager) DestroySession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		m.mu.Lock()
		delete(m.sessions, c.Value)
		m.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// IsAdmin 判断请求是否携带有效的管理员会话
func (m *Manager) IsAdmin(r *http.Request) bool {
	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		return false
	}

	m.mu.RLock()
	sess, ok := m.sessions[c.Value]
	m.mu.RUnlock()
	if !ok {
		return false
	}
	if time.Now().After(sess.expiresAt) {
		m.mu.Lock()
		delete(m.sessions, c.Value)
		m.mu.Unlock()
		return false
	}
	return true
}

// Cleanup 清理过期会话和过期失败记录
func (m *Manager) Cleanup() {
	now := time.Now()
	m.mu.Lock()
	for k, v := range m.sessions {
		if now.After(v.expiresAt) {
			delete(m.sessions, k)
		}
	}
	m.mu.Unlock()

	m.failMu.Lock()
	for k, v := range m.fails {
		if now.After(v.resetAt) {
			delete(m.fails, k)
		}
	}
	m.failMu.Unlock()
}
