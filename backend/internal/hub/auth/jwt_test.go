package auth

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/shared/agenttoken"
	"github.com/golang-jwt/jwt/v5"
)

const testSecret = "test-secret-that-is-long-enough-32chars"
const testURL = "http://localhost:8080"

func initAll(t *testing.T) {
	t.Helper()
	if err := initJWT(testSecret, testURL); err != nil {
		t.Fatalf("initJWT: %v", err)
	}
	if err := initHandshake(testSecret); err != nil {
		t.Fatalf("initHandshake: %v", err)
	}
}

func TestInit(t *testing.T) {
	initAll(t)
}

func TestGenerateAndValidateUserToken(t *testing.T) {
	initAll(t)

	user := &models.User{Id: "user-123", Name: "test", Email: "test@example.com"}
	token, err := GenerateUserToken(user)
	if err != nil {
		t.Fatalf("GenerateUserToken() error: %v", err)
	}
	if token == "" {
		t.Fatal("GenerateUserToken() returned empty token")
	}

	claims, err := ValidateUserToken(token)
	if err != nil {
		t.Fatalf("ValidateUserToken() error: %v", err)
	}
	if claims.Issuer != "http://localhost:8080" {
		t.Errorf("expected Issuer %q, got %q", "http://localhost:8080", claims.Issuer)
	}
	if claims.Subject != "user-123" {
		t.Errorf("expected Subject %q, got %q", "user-123", claims.Subject)
	}
	if claims.Picture != "" {
		t.Errorf("expected Picture to be empty, got %q", claims.Picture)
	}
	if claims.NotBefore == nil {
		t.Error("expected NotBefore to be set")
	}
	if len(claims.Audience) != 1 || claims.Audience[0] != "user" {
		t.Errorf("expected Audience [\"user\"], got %v", claims.Audience)
	}
	if claims.TokenVersion != 0 {
		t.Errorf("expected TokenVersion 0, got %d", claims.TokenVersion)
	}
}

func TestGenerateAndValidateUserToken_TokenVersion(t *testing.T) {
	initAll(t)

	user := &models.User{Id: "user-123", Name: "test", Email: "test@example.com", TokenVersion: 7}
	token, err := GenerateUserToken(user)
	if err != nil {
		t.Fatalf("GenerateUserToken() error: %v", err)
	}

	claims, err := ValidateUserToken(token)
	if err != nil {
		t.Fatalf("ValidateUserToken() error: %v", err)
	}
	if claims.TokenVersion != 7 {
		t.Errorf("expected TokenVersion 7, got %d", claims.TokenVersion)
	}
}

func TestGenerateAndValidateUserTokenWithPicture(t *testing.T) {
	initAll(t)

	user := &models.User{Id: "user-123", Name: "test", Email: "test@example.com"}
	picture := "https://cdn.example.com/test.png"

	token, err := GenerateUserTokenWithPicture(user, picture)
	if err != nil {
		t.Fatalf("GenerateUserTokenWithPicture() error: %v", err)
	}

	claims, err := ValidateUserToken(token)
	if err != nil {
		t.Fatalf("ValidateUserToken() error: %v", err)
	}
	if claims.Picture != picture {
		t.Errorf("expected Picture %q, got %q", picture, claims.Picture)
	}
}

func TestValidateUserToken_Invalid(t *testing.T) {
	initAll(t)

	_, err := ValidateUserToken("invalid.token.here")
	if err == nil {
		t.Error("ValidateUserToken() expected error for invalid token")
	}
}

func TestValidateUserToken_Expired(t *testing.T) {
	initAll(t)

	now := time.Now().Add(-2 * time.Hour)
	claims := UserClaims{
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(-1 * time.Hour)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	tokenStr, err := token.SignedString(jwtKey)
	if err != nil {
		t.Fatalf("failed to create expired token: %v", err)
	}

	_, err = ValidateUserToken(tokenStr)
	if err == nil {
		t.Error("ValidateUserToken() expected error for expired token")
	}
}

func TestValidateUserToken_WrongIssuer(t *testing.T) {
	initAll(t)

	now := time.Now()
	claims := UserClaims{
		Issuer:    "http://evil.example.com",
		Subject:   "user-123",
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	tokenStr, err := token.SignedString(jwtKey)
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}

	_, err = ValidateUserToken(tokenStr)
	if err == nil {
		t.Error("ValidateUserToken() expected error for wrong issuer")
	}
}

func TestValidateUserToken_MissingSubject(t *testing.T) {
	initAll(t)

	now := time.Now()
	claims := UserClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "http://localhost:8080",
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
			// Subject intentionally omitted
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	tokenStr, err := token.SignedString(jwtKey)
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}

	_, err = ValidateUserToken(tokenStr)
	if err == nil {
		t.Error("ValidateUserToken() expected error for missing subject")
	}
}

func TestValidateUserToken_WrongSigningKey(t *testing.T) {
	initAll(t)

	wrongKey := make([]byte, jwtKeySize)
	if _, err := rand.Read(wrongKey); err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	claims := UserClaims{
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	tokenStr, err := token.SignedString(wrongKey)
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}

	_, err = ValidateUserToken(tokenStr)
	if err == nil {
		t.Error("ValidateUserToken() expected error for wrong signing key")
	}
}

func TestGenerateAndValidateAgentToken(t *testing.T) {
	initAll(t)

	agent := &models.Agent{Id: "agent-456", KeyId: crypto.EncryptedString("key-abc")}
	initialKeyId := agent.KeyId.String()
	compoundToken, err := GenerateAgentToken(agent)
	if err != nil {
		t.Fatalf("GenerateAgentToken() error: %v", err)
	}
	if compoundToken == "" {
		t.Fatal("GenerateAgentToken() returned empty token")
	}
	if agent.KeyId.String() == "" {
		t.Fatal("GenerateAgentToken() expected to set KeyId")
	}
	if agent.KeyId.String() == initialKeyId {
		t.Fatal("GenerateAgentToken() expected to rotate KeyId")
	}
	if agent.SigningPublicKey == "" {
		t.Fatal("GenerateAgentToken() expected to set SigningPublicKey")
	}

	tokenStr, signingKey, mldsaKey, err := agenttoken.Decode(compoundToken)
	if err != nil {
		t.Fatalf("agenttoken.Decode() error: %v", err)
	}
	signingPubBytes, err := base64.StdEncoding.DecodeString(agent.SigningPublicKey)
	if err != nil {
		t.Fatalf("decode SigningPublicKey: %v", err)
	}
	if !signingKey.Public().(ed25519.PublicKey).Equal(ed25519.PublicKey(signingPubBytes)) {
		t.Error("signing key encoded into the token does not match agent.SigningPublicKey")
	}
	if agent.SigningMLDSAPublicKey != base64.StdEncoding.EncodeToString(mldsaKey.PublicKey().Bytes()) {
		t.Error("ML-DSA key encoded into the token does not match agent.SigningMLDSAPublicKey")
	}

	claims, err := ValidateAgentToken(tokenStr)
	if err != nil {
		t.Fatalf("ValidateAgentToken() error: %v", err)
	}
	if claims.Issuer != "http://localhost:8080" {
		t.Errorf("expected Issuer %q, got %q", "http://localhost:8080", claims.Issuer)
	}
	if claims.Subject != "agent-456" {
		t.Errorf("expected Subject %q, got %q", "agent-456", claims.Subject)
	}
	if claims.KeyId != agent.KeyId.String() {
		t.Errorf("expected KeyId %q, got %q", agent.KeyId.String(), claims.KeyId)
	}
	if len(claims.Audience) != 1 || claims.Audience[0] != "agent" {
		t.Errorf("expected Audience [\"agent\"], got %v", claims.Audience)
	}
	if claims.NotBefore == nil {
		t.Error("expected NotBefore to be set")
	}
	if claims.HubPublicKey == "" {
		t.Error("expected HubPublicKey to be set in agent token claims")
	}
	pubKeyBytes, err := base64.StdEncoding.DecodeString(claims.HubPublicKey)
	if err != nil {
		t.Fatalf("HubPublicKey base64 decode error: %v", err)
	}
	if len(pubKeyBytes) != ed25519.PublicKeySize {
		t.Errorf("HubPublicKey decoded length = %d, want %d", len(pubKeyBytes), ed25519.PublicKeySize)
	}
}

func TestSignHandshake(t *testing.T) {
	initAll(t)

	agent := &models.Agent{Id: "agent-sign-test"}
	compoundToken, err := GenerateAgentToken(agent)
	if err != nil {
		t.Fatalf("GenerateAgentToken() error: %v", err)
	}
	tokenStr, _, _, err := agenttoken.Decode(compoundToken)
	if err != nil {
		t.Fatalf("agenttoken.Decode() error: %v", err)
	}
	claims, err := ValidateAgentToken(tokenStr)
	if err != nil {
		t.Fatalf("ValidateAgentToken() error: %v", err)
	}
	pubKeyBytes, err := base64.StdEncoding.DecodeString(claims.HubPublicKey)
	if err != nil {
		t.Fatalf("decode HubPublicKey: %v", err)
	}
	pubKey := ed25519.PublicKey(pubKeyBytes)

	payload := []byte("test-handshake-payload")
	sig, mldsaSig, err := SignHandshake(payload)
	if err != nil {
		t.Fatalf("SignHandshake() error: %v", err)
	}
	if len(sig) != ed25519.SignatureSize {
		t.Errorf("signature length = %d, want %d", len(sig), ed25519.SignatureSize)
	}
	if !ed25519.Verify(pubKey, payload, sig) {
		t.Error("SignHandshake produced a signature that does not verify with the token's hub_pubkey")
	}
	keyHash := sha256.Sum256(HandshakeMLDSAPublicKey())
	if claims.HubMLDSAPublicKeyHash != base64.StdEncoding.EncodeToString(keyHash[:]) {
		t.Error("token hub_mldsa_pubkey_sha256 does not match the hub ML-DSA public key")
	}
	mldsaPubKey, err := mldsa.NewPublicKey(mldsa.MLDSA65(), HandshakeMLDSAPublicKey())
	if err != nil {
		t.Fatalf("NewPublicKey: %v", err)
	}
	if err := mldsa.Verify(mldsaPubKey, payload, mldsaSig, nil); err != nil {
		t.Errorf("SignHandshake produced an invalid ML-DSA signature: %v", err)
	}
}

func TestGenerateAndValidateAgentToken_SetsKeyIdWhenMissing(t *testing.T) {
	initAll(t)

	agent := &models.Agent{Id: "agent-789"}
	compoundToken, err := GenerateAgentToken(agent)
	if err != nil {
		t.Fatalf("GenerateAgentToken() error: %v", err)
	}
	if compoundToken == "" {
		t.Fatal("GenerateAgentToken() returned empty token")
	}
	if agent.KeyId.String() == "" {
		t.Fatal("GenerateAgentToken() expected to set KeyId when missing")
	}

	tokenStr, _, _, err := agenttoken.Decode(compoundToken)
	if err != nil {
		t.Fatalf("agenttoken.Decode() error: %v", err)
	}
	claims, err := ValidateAgentToken(tokenStr)
	if err != nil {
		t.Fatalf("ValidateAgentToken() error: %v", err)
	}
	if claims.Subject != "agent-789" {
		t.Errorf("expected Subject %q, got %q", "agent-789", claims.Subject)
	}
	if claims.KeyId != agent.KeyId.String() {
		t.Errorf("expected KeyId %q, got %q", agent.KeyId.String(), claims.KeyId)
	}
}

func TestGenerateAgentToken_MissingId(t *testing.T) {
	initAll(t)

	agent := &models.Agent{KeyId: crypto.EncryptedString("key-abc")}
	_, err := GenerateAgentToken(agent)
	if err == nil {
		t.Error("GenerateAgentToken() expected error for agent with missing Id")
	}
}

func TestValidateAgentToken_Invalid(t *testing.T) {
	initAll(t)

	_, err := ValidateAgentToken("invalid.token.here")
	if err == nil {
		t.Error("ValidateAgentToken() expected error for invalid token")
	}
}

func TestValidateAgentToken_WrongIssuer(t *testing.T) {
	initAll(t)

	now := time.Now()
	claims := AgentClaims{
		Issuer:    "http://evil.example.com",
		Subject:   "agent-456",
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		Audience:  []string{"agent"},
		KeyId:     "key-abc",
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	tokenStr, err := token.SignedString(jwtKey)
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}

	_, err = ValidateAgentToken(tokenStr)
	if err == nil {
		t.Error("ValidateAgentToken() expected error for wrong issuer")
	}
}

func TestValidateAgentToken_MissingSubject(t *testing.T) {
	initAll(t)

	now := time.Now()
	claims := AgentClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "http://localhost:8080",
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			Audience:  []string{"agent"},
			// Subject intentionally omitted
		},
		KeyId: "key-abc",
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	tokenStr, err := token.SignedString(jwtKey)
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}

	_, err = ValidateAgentToken(tokenStr)
	if err == nil {
		t.Error("ValidateAgentToken() expected error for missing subject")
	}
}

func TestValidateAgentToken_WrongSigningKey(t *testing.T) {
	initAll(t)

	wrongKey := make([]byte, jwtKeySize)
	if _, err := rand.Read(wrongKey); err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	now := time.Now()
	claims := AgentClaims{
		Issuer:    "http://localhost:8080",
		Subject:   "agent-456",
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		Audience:  []string{"agent"},
		KeyId:     "key-abc",
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	tokenStr, err := token.SignedString(wrongKey)
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}

	_, err = ValidateAgentToken(tokenStr)
	if err == nil {
		t.Error("ValidateAgentToken() expected error for wrong signing key")
	}
}

func TestValidateAgentToken_WrongAudience(t *testing.T) {
	initAll(t)

	user := &models.User{Id: "user-123", Name: "test", Email: "test@example.com"}
	tokenStr, err := GenerateUserToken(user)
	if err != nil {
		t.Fatalf("GenerateUserToken() error: %v", err)
	}

	_, err = ValidateAgentToken(tokenStr)
	if err == nil {
		t.Error("ValidateAgentToken() expected error when validating a user token")
	}
}

func tokenAlg(t *testing.T, tokenStr string) string {
	t.Helper()

	token, _, err := jwt.NewParser().ParseUnverified(tokenStr, jwt.MapClaims{})
	if err != nil {
		t.Fatalf("ParseUnverified() error: %v", err)
	}
	alg, _ := token.Header["alg"].(string)
	return alg
}

// legacyEdDSAKey is the key that signed tokens before the switch to HS512
func legacyEdDSAKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()

	seed, err := hkdf.Key(sha256.New, []byte(testSecret), nil, "JWT_SIGNING_KEY", ed25519.SeedSize)
	if err != nil {
		t.Fatalf("hkdf.Key() error: %v", err)
	}
	return ed25519.NewKeyFromSeed(seed)
}

func TestGenerateUserToken_UsesHS512(t *testing.T) {
	initAll(t)

	tokenStr, err := GenerateUserToken(&models.User{Id: "user-123"})
	if err != nil {
		t.Fatalf("GenerateUserToken() error: %v", err)
	}

	if alg := tokenAlg(t, tokenStr); alg != "HS512" {
		t.Errorf("expected alg HS512, got %q", alg)
	}
}

func TestGenerateAgentToken_UsesHS512(t *testing.T) {
	initAll(t)

	compoundToken, err := GenerateAgentToken(&models.Agent{Id: "agent-456"})
	if err != nil {
		t.Fatalf("GenerateAgentToken() error: %v", err)
	}
	tokenStr, _, _, err := agenttoken.Decode(compoundToken)
	if err != nil {
		t.Fatalf("agenttoken.Decode() error: %v", err)
	}

	if alg := tokenAlg(t, tokenStr); alg != "HS512" {
		t.Errorf("expected alg HS512, got %q", alg)
	}
}

func TestValidateUserToken_RejectsLegacyEdDSA(t *testing.T) {
	initAll(t)

	now := time.Now()
	claims := UserClaims{
		Issuer:    testURL,
		Subject:   "user-123",
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		Audience:  []string{"user"},
	}
	tokenStr, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(legacyEdDSAKey(t))
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}

	if _, err := ValidateUserToken(tokenStr); err == nil {
		t.Error("ValidateUserToken() expected error for a legacy EdDSA token")
	}
}

func TestValidateAgentToken_RejectsLegacyEdDSA(t *testing.T) {
	initAll(t)

	now := time.Now()
	claims := AgentClaims{
		Issuer:    testURL,
		Subject:   "agent-456",
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		Audience:  []string{"agent"},
		KeyId:     "key-abc",
	}
	tokenStr, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(legacyEdDSAKey(t))
	if err != nil {
		t.Fatalf("failed to create token: %v", err)
	}

	if _, err := ValidateAgentToken(tokenStr); err == nil {
		t.Error("ValidateAgentToken() expected error for a legacy EdDSA token")
	}
}

func TestValidateTokens_RejectOtherHMACAlgorithms(t *testing.T) {
	initAll(t)

	now := time.Now()
	userClaims := UserClaims{
		Issuer:    testURL,
		Subject:   "user-123",
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		Audience:  []string{"user"},
	}
	agentClaims := AgentClaims{
		Issuer:    testURL,
		Subject:   "agent-456",
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		Audience:  []string{"agent"},
		KeyId:     "key-abc",
	}

	for _, method := range []jwt.SigningMethod{jwt.SigningMethodHS256, jwt.SigningMethodHS384} {
		userToken, err := jwt.NewWithClaims(method, userClaims).SignedString(jwtKey)
		if err != nil {
			t.Fatalf("failed to create %s user token: %v", method.Alg(), err)
		}
		if _, err := ValidateUserToken(userToken); err == nil {
			t.Errorf("ValidateUserToken() expected error for %s", method.Alg())
		}

		agentToken, err := jwt.NewWithClaims(method, agentClaims).SignedString(jwtKey)
		if err != nil {
			t.Fatalf("failed to create %s agent token: %v", method.Alg(), err)
		}
		if _, err := ValidateAgentToken(agentToken); err == nil {
			t.Errorf("ValidateAgentToken() expected error for %s", method.Alg())
		}
	}
}

func TestValidateUserToken_WrongAudience(t *testing.T) {
	initAll(t)

	agent := &models.Agent{Id: "agent-456", KeyId: crypto.EncryptedString("key-abc")}
	tokenStr, err := GenerateAgentToken(agent)
	if err != nil {
		t.Fatalf("GenerateAgentToken() error: %v", err)
	}

	_, err = ValidateUserToken(tokenStr)
	if err == nil {
		t.Error("ValidateUserToken() expected error when validating an agent token")
	}
}
