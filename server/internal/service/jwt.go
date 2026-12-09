// Package service implements core business orchestration, RBAC guards, JWTs,
// background cron tasks, and transactional coordination between repo and api/web layers.
package service

import (
	"fmt"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/golang-jwt/jwt/v5"
)

type JWTService struct {
	memberSecret []byte
	adminSecret  []byte
	accessTTL    time.Duration
}

func NewJWTService(cfg config.Config) *JWTService {
	ttl := cfg.JWTAccessTTL
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	return &JWTService{
		memberSecret: []byte(cfg.JWTMemberSecret),
		adminSecret:  []byte(cfg.JWTAdminSecret),
		accessTTL:    ttl,
	}
}

func (j *JWTService) AccessTTLSeconds() int64 {
	return int64(j.accessTTL.Seconds())
}

type memberClaims struct {
	Typ          string `json:"typ"`
	MemberID     string `json:"mid"`
	FamilyID     string `json:"fid"`
	FamilyCode   string `json:"fc"`
	Username     string `json:"un"`
	Role         string `json:"role"`
	TokenVersion int64  `json:"ver"`
	jwt.RegisteredClaims
}

type adminClaims struct {
	Typ                string `json:"typ"`
	AdminID            string `json:"aid"`
	Email              string `json:"email"`
	Name               string `json:"name"`
	Role               string `json:"role"`
	TokenVersion       int64  `json:"ver"`
	TwoFASetupRequired bool   `json:"twofa_req,omitempty"`
	Scope              string `json:"scope,omitempty"`
	jwt.RegisteredClaims
}

func (j *JWTService) SignMemberAccess(p domain.MemberPrincipal, now time.Time) (string, error) {
	claims := memberClaims{
		Typ:          "member_access",
		MemberID:     p.MemberID,
		FamilyID:     p.FamilyID,
		FamilyCode:   p.FamilyCode,
		Username:     p.Username,
		Role:         p.Role,
		TokenVersion: p.TokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   p.MemberID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(j.accessTTL)),
			Issuer:    "dear-baby-member",
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(j.memberSecret)
}

func (j *JWTService) ParseMemberAccess(tokenStr string) (domain.MemberPrincipal, error) {
	var p domain.MemberPrincipal
	tok, err := jwt.ParseWithClaims(tokenStr, &memberClaims{}, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return j.memberSecret, nil
	})
	if err != nil || !tok.Valid {
		return p, domain.ErrUnauthorized("登录凭证无效或已过期")
	}
	c, ok := tok.Claims.(*memberClaims)
	if !ok || c.Typ != "member_access" || c.MemberID == "" || c.FamilyID == "" {
		return p, domain.ErrUnauthorized("登录凭证无效")
	}
	return domain.MemberPrincipal{
		MemberID:     c.MemberID,
		FamilyID:     c.FamilyID,
		FamilyCode:   c.FamilyCode,
		Username:     c.Username,
		Role:         c.Role,
		TokenVersion: c.TokenVersion,
	}, nil
}

func (j *JWTService) SignAdminAccess(p domain.AdminPrincipal, now time.Time) (string, error) {
	scope := p.Scope
	if scope == "" {
		scope = domain.AdminScopeFull
	}
	claims := adminClaims{
		Typ:                "admin_access",
		AdminID:            p.AdminID,
		Email:              p.Email,
		Name:               p.Name,
		Role:               p.Role,
		TokenVersion:       p.TokenVersion,
		TwoFASetupRequired: p.TwoFASetupRequired,
		Scope:              scope,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   p.AdminID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(j.accessTTL)),
			Issuer:    "dear-baby-admin",
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(j.adminSecret)
}

func (j *JWTService) ParseAdminAccess(tokenStr string) (domain.AdminPrincipal, error) {
	var p domain.AdminPrincipal
	tok, err := jwt.ParseWithClaims(tokenStr, &adminClaims{}, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return j.adminSecret, nil
	})
	if err != nil || !tok.Valid {
		return p, domain.ErrUnauthorized("管理员凭证无效或已过期")
	}
	c, ok := tok.Claims.(*adminClaims)
	if !ok || c.Typ != "admin_access" || c.AdminID == "" {
		return p, domain.ErrUnauthorized("管理员凭证无效")
	}
	return domain.AdminPrincipal{
		AdminID:            c.AdminID,
		Email:              c.Email,
		Name:               c.Name,
		Role:               c.Role,
		TokenVersion:       c.TokenVersion,
		TwoFASetupRequired: c.TwoFASetupRequired,
		Scope:              c.Scope,
	}, nil
}
