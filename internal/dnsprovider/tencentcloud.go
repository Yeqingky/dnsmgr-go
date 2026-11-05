package dnsprovider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

type tencentCloudClient struct {
	baseURL   string
	endpoint  string
	secretID  string
	secretKey string
	service   string
	version   string
	region    string
	client    *http.Client
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func tencentCloudSignature(secretID, secretKey, service, endpoint, timestamp, payload string) string {
	canonicalHeaders := "content-type:application/json; charset=utf-8\n" +
		"host:" + endpoint + "\n"
	canonicalRequest := "POST\n/\n\n" + canonicalHeaders + "\n" +
		"content-type;host\n" + sha256Hex([]byte(payload))

	date := time.Unix(0, 0)
	if parsed, err := strconv.ParseInt(timestamp, 10, 64); err == nil {
		date = time.Unix(parsed, 0).UTC()
	}
	dateString := date.Format("2006-01-02")
	credentialScope := dateString + "/" + service + "/tc3_request"
	stringToSign := "TC3-HMAC-SHA256\n" + timestamp + "\n" + credentialScope + "\n" +
		sha256Hex([]byte(canonicalRequest))

	secretDate := hmacSHA256([]byte("TC3"+secretKey), dateString)
	secretService := hmacSHA256(secretDate, service)
	secretSigning := hmacSHA256(secretService, "tc3_request")
	signature := hex.EncodeToString(hmacSHA256(secretSigning, stringToSign))

	return "TC3-HMAC-SHA256 Credential=" + secretID + "/" + credentialScope +
		", SignedHeaders=content-type;host, Signature=" + signature
}

func (c *tencentCloudClient) request(ctx context.Context, action string, payload map[string]any) (map[string]any, error) {
	if payload == nil {
		payload = map[string]any{}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	authorization := tencentCloudSignature(c.secretID, c.secretKey, c.service, c.endpoint, timestamp, string(body))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", authorization)
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Timestamp", timestamp)
	req.Header.Set("X-TC-Version", c.version)
	if c.region != "" {
		req.Header.Set("X-TC-Region", c.region)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var envelope struct {
		Response map[string]any `json:"Response"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("tencentcloud: decode response: %w", err)
	}
	if envelope.Response == nil {
		return nil, fmt.Errorf("tencentcloud: request failed with status %d", resp.StatusCode)
	}
	if apiError := asMap(envelope.Response["Error"]); apiError != nil {
		message := asString(apiError["Message"])
		if message == "" {
			message = asString(apiError["Code"])
		}
		return nil, fmt.Errorf("tencentcloud: %s", message)
	}
	return envelope.Response, nil
}
