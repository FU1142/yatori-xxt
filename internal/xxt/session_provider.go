package xxt

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yatori-dev/yatori-xxt/internal/account"
	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
	"golang.org/x/sync/singleflight"
)

const validationTTL = 5 * time.Minute

type Acquirer interface {
	Acquire(context.Context, string) (*xxtapi.Session, error)
}

type ClientFactory interface {
	Client(string) *Client
}

type Provider struct {
	accounts *account.Service
	validate func(context.Context, *xxtapi.Session) (*Identity, error)
	login    func(context.Context, *xxtapi.Session) error
	group    singleflight.Group
	mu       sync.Mutex
	cache    map[string]validatedSession
	versions map[string]uint64
	now      func() time.Time
	parent   *Provider
}

type validatedSession struct {
	account     string
	password    string
	cookies     []*http.Cookie
	userID      string
	validatedAt time.Time
	version     sessionVersion
}

type sessionVersion struct {
	local  uint64
	parent uint64
}

func NewProvider(accounts *account.Service) *Provider {
	return &Provider{
		accounts: accounts,
		validate: FetchIdentityFromCache,
		login:    Login,
		cache:    map[string]validatedSession{},
		versions: map[string]uint64{},
		now:      time.Now,
	}
}

func (p *Provider) Client(accountID string) *Client {
	return NewClient(p, accountID)
}

func (p *Provider) Acquire(ctx context.Context, accountID string) (*xxtapi.Session, error) {
	accountID = strings.TrimSpace(accountID)
	if p == nil || p.accounts == nil || accountID == "" {
		return nil, errors.New("学习通账号会话不存在")
	}
	if cached, ok := p.cached(accountID); ok {
		return cacheFromSession(cached), nil
	}
	version := p.versionFor(accountID)
	result, err, _ := p.group.Do(accountID+":"+strconv.FormatUint(version.local, 10)+":"+strconv.FormatUint(version.parent, 10), func() (any, error) {
		if cached, ok := p.cached(accountID); ok {
			return cached, nil
		}
		accountPO, cookies, err := p.accounts.LoadLearningSession(accountID)
		if err != nil {
			return validatedSession{}, err
		}
		current := validatedSession{account: accountPO.Account, password: accountPO.Password, cookies: cloneCookies(cookies), version: version}
		if len(current.cookies) > 0 {
			cache := cacheFromSession(current)
			identity, identityErr := p.validate(ctx, cache)
			if identityErr == nil {
				current.cookies = cloneCookies(cache.GetCookies())
				current.userID = identity.PlatformUserID
				current.validatedAt = p.now()
				if !p.store(accountID, current, version) {
					return validatedSession{}, ErrSessionExpired
				}
				return current, nil
			}
			if !errors.Is(identityErr, ErrSessionExpired) {
				return validatedSession{}, identityErr
			}
		}
		if strings.TrimSpace(current.password) == "" {
			return validatedSession{}, ErrSessionExpired
		}
		cache := NewSession(current.account, current.password)
		if err := p.login(ctx, cache); err != nil {
			return validatedSession{}, err
		}
		identity, err := p.validate(ctx, cache)
		if err != nil {
			return validatedSession{}, err
		}
		if err := p.accounts.UpdateLearningSession(accountID, cache.GetCookies(), identity.PlatformUserID, accountPO.SessionUpdatedAt); err != nil {
			return validatedSession{}, err
		}
		current.cookies = cloneCookies(cache.GetCookies())
		current.userID = identity.PlatformUserID
		current.validatedAt = p.now()
		if !p.store(accountID, current, version) {
			return validatedSession{}, ErrSessionExpired
		}
		return current, nil
	})
	if err != nil {
		return nil, err
	}
	return cacheFromSession(result.(validatedSession)), nil
}

func (p *Provider) versionFor(accountID string) sessionVersion {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.versionLocked(accountID)
}

func (p *Provider) versionLocked(accountID string) sessionVersion {
	v := sessionVersion{local: p.versions[accountID]}
	if p.parent != nil {
		v.parent = p.parent.versionFor(accountID).local
	}
	return v
}

func (p *Provider) Invalidate(accountID string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	delete(p.cache, accountID)
	p.versions[accountID]++
	p.mu.Unlock()
}

func (p *Provider) cached(accountID string) (validatedSession, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cached, ok := p.cache[accountID]
	if !ok || p.versionLocked(accountID) != cached.version || p.now().Sub(cached.validatedAt) >= validationTTL {
		return validatedSession{}, false
	}
	cached.cookies = cloneCookies(cached.cookies)
	return cached, true
}

func (p *Provider) store(accountID string, value validatedSession, version sessionVersion) bool {
	value.cookies = cloneCookies(value.cookies)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.versionLocked(accountID) != version {
		return false
	}
	p.cache[accountID] = value
	return true
}

func cacheFromSession(value validatedSession) *xxtapi.Session {
	cache := NewSession(value.account, value.password)
	cache.UserID = value.userID
	cache.SetCookies(cloneCookies(value.cookies))
	if cache.UserID == "" {
		for _, cookie := range cache.GetCookies() {
			if cookie != nil && (cookie.Name == "_uid" || cookie.Name == "UID") {
				cache.UserID = cookie.Value
				break
			}
		}
	}
	return cache
}

func cloneCookies(cookies []*http.Cookie) []*http.Cookie {
	cloned := make([]*http.Cookie, 0, len(cookies))
	for _, cookie := range cookies {
		if cookie == nil {
			continue
		}
		copy := *cookie
		cloned = append(cloned, &copy)
	}
	return cloned
}
