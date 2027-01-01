package auth

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/shared/agenttoken"
	"github.com/golang-jwt/jwt/v5"
)

var (
	jwtKey     []byte
	issuer     string
	userParser *jwt.Parser
	// expiredUserParser also accepts tokens that expired while their cookie lives on
	expiredUserParser *jwt.Parser
	agentParser       *jwt.Parser
)

const (
	tokenExpiry = 24 * time.Hour
	// The cookie outlives its token, so the hub can tell an expired session from
	// a missing or revoked one. An expired token grants nothing.
	authCookieLifetime = 30 * 24 * time.Hour
	jwtKeySize         = 64 // HS512 key length in bytes, at least the SHA-512 output size (RFC 7518 section 3.2)
)

// UserClaims only identify the session. Profile data such as the role is loaded from the
// database on every request, so it cannot go stale or outlive a change.
type UserClaims struct {
	jwt.RegisteredClaims
	// The OIDC profile picture is not persisted, so it is carried in the token
	Picture      string `json:"picture,omitempty"`
	TokenVersion int64  `json:"ver"`
}

type AgentClaims struct {
	jwt.RegisteredClaims
	KeyId        string `json:"kid"`        // To invalidate old tokens when a new one is issued
	HubPublicKey string `json:"hub_pubkey"` // Base64-encoded Ed25519 public key for hub identity verification
	// Only the hash, the ML-DSA key itself would make the token too large for the Authorization header
	HubMLDSAPublicKeyHash string `json:"hub_mldsa_pubkey_sha256"`
}

func initJWT(appSecret, appURL string) error {
	key, err := hkdf.Key(sha512.New, []byte(appSecret), nil, "JWT_HMAC_KEY", jwtKeySize)
	if err != nil {
		return fmt.Errorf("auth.initJWT: %w", err)
	}

	jwtKey = key
	issuer = appURL

	userOptions := []jwt.ParserOption{
		jwt.WithIssuer(appURL),
		jwt.WithExpirationRequired(),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS512.Alg()}),
		jwt.WithIssuedAt(),
		jwt.WithNotBeforeRequired(),
		jwt.WithStrictDecoding(),
		jwt.WithAudience("user"),
	}
	userParser = jwt.NewParser(userOptions...)
	expiredUserParser = jwt.NewParser(append(userOptions, jwt.WithLeeway(authCookieLifetime))...)

	agentParser = jwt.NewParser(
		jwt.WithIssuer(appURL),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS512.Alg()}),
		jwt.WithIssuedAt(),
		jwt.WithNotBeforeRequired(),
		jwt.WithStrictDecoding(),
		jwt.WithAudience("agent"),
	)
	return nil
}

func GenerateUserToken(user *models.User) (string, error) {
	return GenerateUserTokenWithPicture(user, "")
}

func GenerateUserTokenWithPicture(user *models.User, picture string) (string, error) {
	now := time.Now()

	claims := UserClaims{
		Issuer:       issuer,
		Subject:      user.Id,
		IssuedAt:     jwt.NewNumericDate(now),
		NotBefore:    jwt.NewNumericDate(now),
		ExpiresAt:    jwt.NewNumericDate(now.Add(tokenExpiry)),
		Audience:     []string{"user"},
		Picture:      picture,
		TokenVersion: user.TokenVersion,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	return token.SignedString(jwtKey)
}

func ValidateUserToken(tokenString string) (*UserClaims, error) {
	return parseUserToken(userParser, tokenString)
}

// ParseExpiredUserToken returns the claims of a token that ValidateUserToken
// rejected with jwt.ErrTokenExpired, if nothing else is wrong with it. The
// claims only tell whose session expired and must not authenticate anyone.
func ParseExpiredUserToken(tokenString string) (*UserClaims, error) {
	return parseUserToken(expiredUserParser, tokenString)
}

func parseUserToken(parser *jwt.Parser, tokenString string) (*UserClaims, error) {
	token, err := parser.ParseWithClaims(tokenString, &UserClaims{}, func(*jwt.Token) (any, error) {
		return jwtKey, nil
	})

	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*UserClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}

	if claims.Subject == "" {
		return nil, fmt.Errorf("invalid token claims: missing subject")
	}

	return claims, nil
}

func GenerateAgentToken(agent *models.Agent) (string, error) {
	if agent == nil {
		return "", fmt.Errorf("agent is required for token generation")
	}

	if agent.Id == "" {
		return "", fmt.Errorf("agent Id is required for token generation")
	}

	keyId, err := GenerateRandomString(32)
	if err != nil {
		return "", fmt.Errorf("failed to generate agent key Id: %w", err)
	}
	agent.KeyId = crypto.EncryptedString(keyId)

	signingPub, signingPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", fmt.Errorf("failed to generate agent signing key: %w", err)
	}
	agent.SigningPublicKey = base64.StdEncoding.EncodeToString(signingPub)

	mldsaPriv, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return "", fmt.Errorf("failed to generate agent ML-DSA signing key: %w", err)
	}
	agent.SigningMLDSAPublicKey = base64.StdEncoding.EncodeToString(mldsaPriv.PublicKey().Bytes())

	hubMLDSAKeyHash := sha256.Sum256(HandshakeMLDSAPublicKey())

	now := time.Now()

	claims := AgentClaims{
		Issuer:       issuer,
		Subject:      agent.Id,
		IssuedAt:     jwt.NewNumericDate(now),
		NotBefore:    jwt.NewNumericDate(now),
		Audience:     []string{"agent"},
		KeyId:        agent.KeyId.String(),
		HubPublicKey: base64.StdEncoding.EncodeToString(handshakePrivKey.Public().(ed25519.PublicKey)),

		HubMLDSAPublicKeyHash: base64.StdEncoding.EncodeToString(hubMLDSAKeyHash[:]),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	signedToken, err := token.SignedString(jwtKey)
	if err != nil {
		return "", err
	}

	return agenttoken.Encode(signedToken, signingPriv.Seed(), mldsaPriv.Bytes())
}

func ValidateAgentToken(tokenString string) (*AgentClaims, error) {
	token, err := agentParser.ParseWithClaims(tokenString, &AgentClaims{}, func(*jwt.Token) (any, error) {
		return jwtKey, nil
	})

	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*AgentClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token claims")
	}

	if claims.Subject == "" {
		return nil, fmt.Errorf("invalid token claims: missing subject")
	}

	return claims, nil
}
