package api

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	qrcode "github.com/skip2/go-qrcode"
	"go.uber.org/zap"
)

// Mobile app pairing.
//
// A signed-in user asks for a pairing code from Settings > Mobile App. The dashboard
// shows it as a QR code holding an infrapilot://pair link with the instance URL and
// the code. The mobile app scans it and redeems the code at POST /mobile/pair, which
// mints an ordinary API key for that user. The code is single use, lives for a few
// minutes and only its hash is stored, so a photo of the screen is worthless once
// the phone has paired. Revoking a device deletes its API key.

const (
	mobilePairingTTL    = 5 * time.Minute
	mobilePairingURI    = "infrapilot://pair"
	mobileKeyNamePrefix = "Mobile: "
	mobileDeviceNameMax = 64
)

type createMobilePairingRequest struct {
	// InstanceURL is the address the phone should use to reach this instance. The
	// dashboard sends its own origin; the user can override it (localhost is not
	// reachable from a phone).
	InstanceURL string `json:"instance_url" binding:"required"`
}

type mobilePairingResponse struct {
	PairingURI  string    `json:"pairing_uri"`
	QRCode      string    `json:"qr_code"` // data:image/png;base64,...
	InstanceURL string    `json:"instance_url"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type redeemMobilePairingRequest struct {
	Code       string `json:"code" binding:"required"`
	DeviceName string `json:"device_name"`
}

type mobileDevice struct {
	ID         uuid.UUID  `json:"id"` // the API key id; DELETE /api-keys/:id revokes it
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// normalizeInstanceURL accepts an absolute https URL (the app refuses cleartext) and returns it without
// credentials, query, fragment or trailing slash.
func normalizeInstanceURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("instance_url must be an absolute https URL")
	}
	if u.Scheme != "https" {
		return "", errors.New("the mobile app only connects over HTTPS. Use this instance's https:// address")
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}

func buildMobilePairingURI(instanceURL, code string) string {
	q := url.Values{}
	q.Set("url", instanceURL)
	q.Set("code", code)
	return mobilePairingURI + "?" + q.Encode()
}

func generatePairingCode() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate pairing code: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func sanitizeDeviceName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "Mobile device"
	}
	if r := []rune(name); len(r) > mobileDeviceNameMax {
		name = string(r[:mobileDeviceNameMax])
	}
	return name
}

// createMobilePairing issues a short-lived pairing code for the current user.
func (h *Handler) createMobilePairing(c *gin.Context) {
	orgID := c.MustGet("org_id").(uuid.UUID)
	userID := c.MustGet("user_id").(uuid.UUID)
	ctx := c.Request.Context()

	var req createMobilePairingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	instanceURL, err := normalizeInstanceURL(req.InstanceURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	code, err := generatePairingCode()
	if err != nil {
		h.logger.Error("failed to generate pairing code", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create pairing code"})
		return
	}

	// Drop codes that expired without being used, and any earlier unused code of
	// this user: only the newest QR on screen should work.
	_, _ = h.db.Exec(ctx, `
		DELETE FROM mobile_pairing_codes
		WHERE used_at IS NULL AND (expires_at < NOW() OR user_id = $1)
	`, userID)

	id := uuid.New()
	expiresAt := time.Now().Add(mobilePairingTTL)
	if _, err := h.db.Exec(ctx, `
		INSERT INTO mobile_pairing_codes (id, org_id, user_id, code_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5)
	`, id, orgID, userID, hashAPIKey(code), expiresAt); err != nil {
		h.logger.Error("failed to store pairing code", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create pairing code"})
		return
	}

	uri := buildMobilePairingURI(instanceURL, code)
	png, err := qrcode.Encode(uri, qrcode.Medium, 320)
	if err != nil {
		h.logger.Error("failed to render pairing QR code", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to render QR code"})
		return
	}

	h.auditLog(c, userID, orgID, "mobile.pairing.create", "mobile_pairing", id, gin.H{"instance_url": instanceURL})

	c.JSON(http.StatusCreated, mobilePairingResponse{
		PairingURI:  uri,
		QRCode:      "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
		InstanceURL: instanceURL,
		ExpiresAt:   expiresAt,
	})
}

// redeemMobilePairing is public: the pairing code is the credential. It burns the
// code and returns a new API key for the user who created it.
func (h *Handler) redeemMobilePairing(c *gin.Context) {
	ctx := c.Request.Context()

	var req redeemMobilePairingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code is required"})
		return
	}
	deviceName := sanitizeDeviceName(req.DeviceName)

	tx, err := h.db.Begin(ctx)
	if err != nil {
		h.logger.Error("failed to begin pairing tx", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "pairing failed"})
		return
	}
	defer tx.Rollback(ctx)

	var pairingID, orgID, userID uuid.UUID
	err = tx.QueryRow(ctx, `
		UPDATE mobile_pairing_codes
		SET used_at = NOW(), device_name = $2
		WHERE code_hash = $1 AND used_at IS NULL AND expires_at > NOW()
		RETURNING id, org_id, user_id
	`, hashAPIKey(strings.TrimSpace(req.Code)), deviceName).Scan(&pairingID, &orgID, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "pairing code is invalid, expired or already used"})
		return
	}
	if err != nil {
		h.logger.Error("failed to redeem pairing code", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "pairing failed"})
		return
	}

	key, err := generateAPIKey()
	if err != nil {
		h.logger.Error("failed to generate mobile api key", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "pairing failed"})
		return
	}
	keyID := uuid.New()
	if _, err := tx.Exec(ctx, `
		INSERT INTO api_keys (id, org_id, user_id, name, key_prefix, key_hash, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
	`, keyID, orgID, userID, mobileKeyNamePrefix+deviceName, keyDisplayPrefix(key), hashAPIKey(key)); err != nil {
		h.logger.Error("failed to create mobile api key", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "pairing failed"})
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE mobile_pairing_codes SET api_key_id = $2 WHERE id = $1`, pairingID, keyID); err != nil {
		h.logger.Error("failed to link mobile api key", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "pairing failed"})
		return
	}

	var email, role, orgName string
	if err := tx.QueryRow(ctx, `
		SELECT u.email, u.role, o.name
		FROM users u JOIN organizations o ON o.id = u.org_id
		WHERE u.id = $1
	`, userID).Scan(&email, &role, &orgName); err != nil {
		h.logger.Error("failed to load pairing user", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "pairing failed"})
		return
	}

	if err := tx.Commit(ctx); err != nil {
		h.logger.Error("failed to commit pairing", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "pairing failed"})
		return
	}

	h.auditLog(c, userID, orgID, "mobile.pairing.redeem", "api_key", keyID, gin.H{"device_name": deviceName})

	c.JSON(http.StatusOK, gin.H{
		"api_key":   key,
		"device_id": keyID,
		"user":      gin.H{"id": userID, "email": email, "role": role},
		"org":       gin.H{"id": orgID, "name": orgName},
	})
}

// listMobileDevices lists the current user's paired devices.
func (h *Handler) listMobileDevices(c *gin.Context) {
	orgID := c.MustGet("org_id").(uuid.UUID)
	userID := c.MustGet("user_id").(uuid.UUID)

	rows, err := h.db.Query(c.Request.Context(), `
		SELECT k.id, COALESCE(p.device_name, k.name), k.created_at, k.last_used_at
		FROM api_keys k
		JOIN mobile_pairing_codes p ON p.api_key_id = k.id
		WHERE k.org_id = $1 AND k.user_id = $2
		ORDER BY k.created_at DESC
	`, orgID, userID)
	if err != nil {
		h.logger.Error("failed to list mobile devices", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list devices"})
		return
	}
	defer rows.Close()

	devices := []mobileDevice{}
	for rows.Next() {
		var d mobileDevice
		if err := rows.Scan(&d.ID, &d.Name, &d.CreatedAt, &d.LastUsedAt); err != nil {
			continue
		}
		devices = append(devices, d)
	}
	c.JSON(http.StatusOK, devices)
}
