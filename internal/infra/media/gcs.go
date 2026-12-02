package media

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

const (
	defaultGCSEndpoint = "https://storage.googleapis.com"
	defaultGCSTokenURL = "https://oauth2.googleapis.com/token"
	gcsScope           = "https://www.googleapis.com/auth/devstorage.read_write"
)

type gcpServiceAccount struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

// GCSBlobStore implements domain.BlobStore and domain.BlobSigner for Google Cloud Storage
// using service-account JSON credentials and V4 signed URLs.
type GCSBlobStore struct {
	bucket         string
	clientEmail    string
	privateKey     *rsa.PrivateKey
	endpoint       string
	publicEndpoint string
	tokenURL       string
	client         *http.Client
	clock          func() time.Time

	tokenMu     sync.Mutex
	cachedToken string
	tokenExpiry time.Time
}

// NewGCSBlobStore creates a Google Cloud Storage adapter from a service account JSON payload or file path.
func NewGCSBlobStore(endpoint, bucket, credentialsJSON, credentialsFile string) (*GCSBlobStore, error) {
	if bucket == "" {
		bucket = "taipan"
	}
	raw := []byte(strings.TrimSpace(credentialsJSON))
	if len(raw) == 0 && credentialsFile != "" {
		b, err := os.ReadFile(credentialsFile)
		if err != nil {
			return nil, fmt.Errorf("read gcp credentials file: %w", err)
		}
		raw = b
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("gcp credentials json or file is required")
	}
	var sa gcpServiceAccount
	if err := json.Unmarshal(raw, &sa); err != nil {
		return nil, fmt.Errorf("parse gcp service account json: %w", err)
	}
	if sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, fmt.Errorf("gcp service account requires client_email and private_key")
	}
	key, err := parseRSAPrivateKey(sa.PrivateKey)
	if err != nil {
		return nil, err
	}
	if endpoint == "" {
		endpoint = defaultGCSEndpoint
	}
	endpoint = strings.TrimRight(endpoint, "/")
	tokenURL := sa.TokenURI
	if tokenURL == "" {
		tokenURL = defaultGCSTokenURL
	}
	return &GCSBlobStore{
		bucket:         bucket,
		clientEmail:    sa.ClientEmail,
		privateKey:     key,
		endpoint:       endpoint,
		publicEndpoint: endpoint,
		tokenURL:       tokenURL,
		client:         http.DefaultClient,
		clock:          time.Now,
	}, nil
}

// SetPublicEndpoint overrides the base URL used when generating signed delivery URLs.
func (s *GCSBlobStore) SetPublicEndpoint(endpoint string) {
	if endpoint != "" {
		s.publicEndpoint = strings.TrimRight(endpoint, "/")
	}
}

func (s *GCSBlobStore) Put(ctx context.Context, key, contentType string, r io.Reader) (domain.BlobObject, error) {
	if strings.TrimSpace(key) == "" {
		return domain.BlobObject{}, fmt.Errorf("blob key is required")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	token, err := s.accessToken(ctx)
	if err != nil {
		return domain.BlobObject{}, err
	}
	target := fmt.Sprintf("%s/upload/storage/v1/b/%s/o?uploadType=media&name=%s", s.endpoint, url.PathEscape(s.bucket), url.QueryEscape(key))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, r)
	if err != nil {
		return domain.BlobObject{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", contentType)
	resp, err := s.client.Do(req)
	if err != nil {
		return domain.BlobObject{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return domain.BlobObject{}, fmt.Errorf("gcs upload failed (%s): %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	var out struct {
		Size string `json:"size"`
		ETag string `json:"etag"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return domain.BlobObject{}, fmt.Errorf("decode gcs upload response: %w", err)
	}
	size, _ := strconv.ParseInt(out.Size, 10, 64)
	return domain.BlobObject{Key: key, ContentType: contentType, Size: size, ETag: strings.Trim(out.ETag, `"`)}, nil
}

func (s *GCSBlobStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	token, err := s.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	target := fmt.Sprintf("%s/storage/v1/b/%s/o/%s?alt=media", s.endpoint, url.PathEscape(s.bucket), url.PathEscape(key))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, fmt.Errorf("gcs download failed (%s): %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return resp.Body, nil
}

func (s *GCSBlobStore) Delete(ctx context.Context, key string) error {
	token, err := s.accessToken(ctx)
	if err != nil {
		return err
	}
	target := fmt.Sprintf("%s/storage/v1/b/%s/o/%s", s.endpoint, url.PathEscape(s.bucket), url.PathEscape(key))
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("gcs delete failed (%s): %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (s *GCSBlobStore) PublicURL(key string) string {
	return fmt.Sprintf("%s/%s/%s", s.publicEndpoint, url.PathEscape(s.bucket), escapeBlobPath(key))
}

func (s *GCSBlobStore) SignedURL(_ context.Context, key string, expiry time.Duration) (string, error) {
	if expiry <= 0 || expiry > 15*time.Minute {
		expiry = 5 * time.Minute
	}
	u, err := url.Parse(s.publicEndpoint)
	if err != nil {
		return "", err
	}
	now := s.clock().UTC()
	dateStamp := now.Format("20060102")
	timestamp := now.Format("20060102T150405Z")
	credentialScope := fmt.Sprintf("%s/auto/storage/goog4_request", dateStamp)
	credential := fmt.Sprintf("%s/%s", s.clientEmail, credentialScope)

	basePath := strings.TrimRight(u.EscapedPath(), "/")
	canonicalURI := fmt.Sprintf("%s/%s/%s", basePath, url.PathEscape(s.bucket), escapeBlobPath(key))

	q := url.Values{}
	q.Set("X-Goog-Algorithm", "GOOG4-RSA-SHA256")
	q.Set("X-Goog-Credential", credential)
	q.Set("X-Goog-Date", timestamp)
	q.Set("X-Goog-Expires", strconv.FormatInt(int64(expiry.Seconds()), 10))
	q.Set("X-Goog-SignedHeaders", "host")
	canonicalQuery := strings.ReplaceAll(q.Encode(), "+", "%20")

	canonicalRequest := strings.Join([]string{
		http.MethodGet,
		canonicalURI,
		canonicalQuery,
		"host:" + u.Host,
		"",
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")
	reqHash := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := strings.Join([]string{
		"GOOG4-RSA-SHA256",
		timestamp,
		credentialScope,
		hex.EncodeToString(reqHash[:]),
	}, "\n")
	digest := sha256.Sum256([]byte(stringToSign))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s://%s%s?%s&X-Goog-Signature=%s", u.Scheme, u.Host, canonicalURI, canonicalQuery, hex.EncodeToString(sig)), nil
}

func (s *GCSBlobStore) accessToken(ctx context.Context) (string, error) {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	now := s.clock().UTC()
	if s.cachedToken != "" && now.Add(30*time.Second).Before(s.tokenExpiry) {
		return s.cachedToken, nil
	}
	assertion, err := s.signedJWT(now)
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("gcs token exchange failed (%s): %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("gcs token exchange returned empty access_token")
	}
	if out.ExpiresIn <= 0 {
		out.ExpiresIn = 3600
	}
	s.cachedToken = out.AccessToken
	s.tokenExpiry = now.Add(time.Duration(out.ExpiresIn) * time.Second)
	return s.cachedToken, nil
}

func (s *GCSBlobStore) signedJWT(now time.Time) (string, error) {
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{
		"iss":   s.clientEmail,
		"scope": gcsScope,
		"aud":   s.tokenURL,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func parseRSAPrivateKey(pemStr string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("invalid gcp private_key pem")
	}
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := k.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("gcp private_key is not RSA")
		}
		return rsaKey, nil
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	return nil, fmt.Errorf("unsupported gcp private_key format")
}
