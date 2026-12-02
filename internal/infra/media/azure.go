package media

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/codercollo/taipan/internal/domain"
)

const (
	azureAPIVersion = "2020-10-02"
	azureSASVersion = "2018-11-09"
	azureBlockSize  = 4 << 20
)

// AzureBlobStore implements domain.BlobStore and domain.BlobSigner for Azure Blob Storage.
type AzureBlobStore struct {
	account        string
	key            []byte
	container      string
	endpoint       string
	publicEndpoint string
	client         *http.Client
	clock          func() time.Time
}

// NewAzureBlobStore creates an Azure Blob Storage adapter using SharedKey credentials.
func NewAzureBlobStore(endpoint, container, account, accountKey string) (*AzureBlobStore, error) {
	if account == "" || accountKey == "" {
		return nil, fmt.Errorf("azure storage account and key are required")
	}
	if container == "" {
		container = "taipan"
	}
	decodedKey, err := base64.StdEncoding.DecodeString(accountKey)
	if err != nil {
		return nil, fmt.Errorf("decode azure storage key: %w", err)
	}
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://%s.blob.core.windows.net", account)
	}
	endpoint = strings.TrimRight(endpoint, "/")
	return &AzureBlobStore{
		account:        account,
		key:            decodedKey,
		container:      container,
		endpoint:       endpoint,
		publicEndpoint: endpoint,
		client:         http.DefaultClient,
		clock:          time.Now,
	}, nil
}

// SetPublicEndpoint overrides the base URL used when generating signed delivery URLs.
func (s *AzureBlobStore) SetPublicEndpoint(endpoint string) {
	if endpoint != "" {
		s.publicEndpoint = strings.TrimRight(endpoint, "/")
	}
}

func (s *AzureBlobStore) Put(ctx context.Context, key, contentType string, r io.Reader) (domain.BlobObject, error) {
	if strings.TrimSpace(key) == "" {
		return domain.BlobObject{}, fmt.Errorf("blob key is required")
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	buf := make([]byte, azureBlockSize)
	var blockIDs []string
	var total int64
	for idx := 0; ; idx++ {
		n, err := io.ReadFull(r, buf)
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return domain.BlobObject{}, err
		}
		if n > 0 {
			blockID := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%08d", idx)))
			if err := s.putBlock(ctx, key, blockID, buf[:n]); err != nil {
				return domain.BlobObject{}, err
			}
			blockIDs = append(blockIDs, blockID)
			total += int64(n)
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
	}
	if len(blockIDs) == 0 {
		etag, err := s.putEmptyBlob(ctx, key, contentType)
		if err != nil {
			return domain.BlobObject{}, err
		}
		return domain.BlobObject{Key: key, ContentType: contentType, Size: 0, ETag: etag}, nil
	}
	etag, err := s.putBlockList(ctx, key, contentType, blockIDs)
	if err != nil {
		return domain.BlobObject{}, err
	}
	return domain.BlobObject{Key: key, ContentType: contentType, Size: total, ETag: etag}, nil
}

func (s *AzureBlobStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	req, err := s.newSignedRequest(ctx, http.MethodGet, s.blobURL(s.endpoint, key), "", nil, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, fmt.Errorf("azure get blob failed (%s): %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return resp.Body, nil
}

func (s *AzureBlobStore) Delete(ctx context.Context, key string) error {
	req, err := s.newSignedRequest(ctx, http.MethodDelete, s.blobURL(s.endpoint, key), "", nil, nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("azure delete blob failed (%s): %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}

func (s *AzureBlobStore) PublicURL(key string) string {
	return s.blobURL(s.publicEndpoint, key)
}

func (s *AzureBlobStore) SignedURL(_ context.Context, key string, expiry time.Duration) (string, error) {
	if expiry <= 0 || expiry > 15*time.Minute {
		expiry = 5 * time.Minute
	}
	now := s.clock().UTC()
	st := now.Add(-1 * time.Minute).Format("2006-01-02T15:04:05Z")
	se := now.Add(expiry).Format("2006-01-02T15:04:05Z")
	canonicalResource := fmt.Sprintf("/blob/%s/%s/%s", s.account, s.container, escapeBlobPath(key))
	stringToSign := strings.Join([]string{
		"r",
		st,
		se,
		canonicalResource,
		"",
		"",
		"",
		azureSASVersion,
		"b",
		"",
		"",
		"",
		"",
		"",
		"",
	}, "\n")
	sig := s.sign(stringToSign)
	q := url.Values{}
	q.Set("sv", azureSASVersion)
	q.Set("st", st)
	q.Set("se", se)
	q.Set("sr", "b")
	q.Set("sp", "r")
	q.Set("sig", sig)
	return s.blobURL(s.publicEndpoint, key) + "?" + q.Encode(), nil
}

func (s *AzureBlobStore) putEmptyBlob(ctx context.Context, key, contentType string) (string, error) {
	headers := map[string]string{
		"x-ms-blob-type":         "BlockBlob",
		"x-ms-blob-content-type": contentType,
	}
	req, err := s.newSignedRequest(ctx, http.MethodPut, s.blobURL(s.endpoint, key), contentType, nil, headers)
	if err != nil {
		return "", err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("azure put blob failed (%s): %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return strings.Trim(resp.Header.Get("ETag"), `"`), nil
}

func (s *AzureBlobStore) putBlock(ctx context.Context, key, blockID string, chunk []byte) error {
	target := s.blobURL(s.endpoint, key) + "?comp=block&blockid=" + url.QueryEscape(blockID)
	req, err := s.newSignedRequest(ctx, http.MethodPut, target, "application/octet-stream", chunk, nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("azure put block failed (%s): %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}

func (s *AzureBlobStore) putBlockList(ctx context.Context, key, contentType string, blockIDs []string) (string, error) {
	type blockListXML struct {
		XMLName xml.Name `xml:"BlockList"`
		Latest  []string `xml:"Latest"`
	}
	payload, err := xml.Marshal(blockListXML{Latest: blockIDs})
	if err != nil {
		return "", err
	}
	body := append([]byte(xml.Header), payload...)
	headers := map[string]string{"x-ms-blob-content-type": contentType}
	target := s.blobURL(s.endpoint, key) + "?comp=blocklist"
	req, err := s.newSignedRequest(ctx, http.MethodPut, target, "application/xml", body, headers)
	if err != nil {
		return "", err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("azure put blocklist failed (%s): %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return strings.Trim(resp.Header.Get("ETag"), `"`), nil
}

func (s *AzureBlobStore) blobURL(base, key string) string {
	return fmt.Sprintf("%s/%s/%s", base, url.PathEscape(s.container), escapeBlobPath(key))
}

func (s *AzureBlobStore) newSignedRequest(ctx context.Context, method, rawURL, contentType string, body []byte, extraHeaders map[string]string) (*http.Request, error) {
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, err
	}
	now := s.clock().UTC().Format(http.TimeFormat)
	req.Header.Set("x-ms-date", now)
	req.Header.Set("x-ms-version", azureAPIVersion)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	contentLength := ""
	if len(body) > 0 {
		contentLength = strconv.Itoa(len(body))
		req.ContentLength = int64(len(body))
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	canonicalHeaders := canonicalizeAzureHeaders(req.Header)
	canonicalResource := s.canonicalResource(req.URL)
	stringToSign := strings.Join([]string{
		method,
		"",
		"",
		contentLength,
		"",
		contentType,
		"",
		"",
		"",
		"",
		"",
		"",
		canonicalHeaders + canonicalResource,
	}, "\n")
	req.Header.Set("Authorization", fmt.Sprintf("SharedKey %s:%s", s.account, s.sign(stringToSign)))
	return req, nil
}

func (s *AzureBlobStore) canonicalResource(u *url.URL) string {
	p := u.EscapedPath()
	if !strings.HasPrefix(p, "/"+s.account+"/") {
		p = "/" + s.account + p
	}
	var b strings.Builder
	b.WriteString(p)
	q := u.Query()
	if len(q) > 0 {
		keys := make([]string, 0, len(q))
		for k := range q {
			keys = append(keys, strings.ToLower(k))
		}
		sort.Strings(keys)
		for _, k := range keys {
			vals := append([]string(nil), q[k]...)
			sort.Strings(vals)
			b.WriteByte('\n')
			b.WriteString(k)
			b.WriteByte(':')
			b.WriteString(strings.Join(vals, ","))
		}
	}
	return b.String()
}

func (s *AzureBlobStore) sign(stringToSign string) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func canonicalizeAzureHeaders(h http.Header) string {
	keys := make([]string, 0)
	for k := range h {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "x-ms-") {
			keys = append(keys, lk)
		}
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		vals := h.Values(k)
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(strings.TrimSpace(strings.Join(vals, ",")))
		b.WriteByte('\n')
	}
	return b.String()
}

func escapeBlobPath(key string) string {
	parts := strings.Split(strings.TrimLeft(key, "/"), "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
