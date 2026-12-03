package queue

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/evolution"
	"github.com/renankeny/conversion-tracker/backend/internal/storage"
	"github.com/renankeny/conversion-tracker/backend/internal/uazapi"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
	"github.com/renankeny/conversion-tracker/backend/internal/wshub"
)

func handleEvolutionConnected(ctx context.Context, deps Deps, inst *domain.WhatsAppInstance, raw json.RawMessage) {
	clearPendingWhatsAppDisconnect(ctx, deps.Redis, inst.ID)

	var d struct {
		JID      string `json:"jid"`
		PushName string `json:"pushName"`
	}
	_ = json.Unmarshal(raw, &d)
	ownerBare := NormalizeBareJID(d.JID)
	profName := strings.TrimSpace(d.PushName)
	profPic := ""

	needStatus := (ownerBare == "" && inst.OwnerJID == "") || (profName == "" && inst.ProfileName == "")
	needAvatar := strings.TrimSpace(inst.ProfilePicURL) == ""
	if inst.ServerURL != "" && inst.InstanceToken != "" && (needStatus || needAvatar) {
		cli := evolution.NewClient(inst.ServerURL, inst.ServerAPIKey)
		if needStatus {
			if st, err := cli.GetStatus(ctx, inst.InstanceToken); err == nil && st != nil {
				if ownerBare == "" && st.MyJID != "" {
					ownerBare = NormalizeBareJID(st.MyJID)
				}
				if profName == "" && st.Name != "" {
					profName = strings.TrimSpace(st.Name)
				}
			}
		}
		effOwner := util.FirstNonEmpty(ownerBare, inst.OwnerJID)
		if needAvatar && effOwner != "" {
			profPic = cli.GetUserAvatar(ctx, inst.InstanceToken, effOwner)
		}
	}
	ownerBare = util.FirstNonEmpty(ownerBare, inst.OwnerJID)
	profName = util.FirstNonEmpty(profName, inst.ProfileName)
	profPic = util.FirstNonEmpty(profPic, inst.ProfilePicURL)

	wasOpen := strings.EqualFold(inst.ConnectionStatus, "OPEN")
	if !wasOpen && (needStatus || needAvatar) && deps.WhatsApp != nil {
		if fresh, err := deps.WhatsApp.GetInstanceByIDUnscoped(ctx, inst.ID); err == nil && fresh != nil {
			wasOpen = strings.EqualFold(fresh.ConnectionStatus, "OPEN")
			if profPic == "" {
				profPic = fresh.ProfilePicURL
			}
		}
	}
	if deps.WhatsApp != nil {
		_ = deps.WhatsApp.UpdateInstanceOwnerAndProfile(ctx, inst.ID, "OPEN", ownerBare, profName, profPic)
	}
	inst.ConnectionStatus = "OPEN"
	wshub.PublishCustom(ctx, deps.Redis, inst.AccountID, "whatsapp_status", map[string]any{
		"instance_id": inst.ID, "status": "OPEN", "owner_jid": ownerBare, "profile_name": profName, "profile_pic_url": profPic,
	})
	if !wasOpen {
		notifyWhatsAppStateChange(deps, inst, true)
	}
}

func handleEvolutionProfile(ctx context.Context, deps Deps, inst *domain.WhatsAppInstance, raw json.RawMessage) {
	clearPendingWhatsAppDisconnect(ctx, deps.Redis, inst.ID)

	var d struct {
		JID           string `json:"jid"`
		ProfileName   string `json:"profileName"`
		ProfilePicURL string `json:"profilePicUrl"`
	}
	if json.Unmarshal(raw, &d) == nil {
		ownerBare := util.FirstNonEmpty(NormalizeBareJID(d.JID), inst.OwnerJID)
		profName := util.FirstNonEmpty(strings.TrimSpace(d.ProfileName), inst.ProfileName)
		profPic := util.FirstNonEmpty(strings.TrimSpace(d.ProfilePicURL), inst.ProfilePicURL)
		if deps.WhatsApp != nil {
			_ = deps.WhatsApp.UpdateInstanceOwnerAndProfile(ctx, inst.ID, "OPEN", ownerBare, profName, profPic)
		}
		inst.ConnectionStatus = "OPEN"
		wshub.PublishCustom(ctx, deps.Redis, inst.AccountID, "whatsapp_status", map[string]any{
			"instance_id": inst.ID, "status": "OPEN", "owner_jid": ownerBare, "profile_name": profName, "profile_pic_url": profPic,
		})
	}
}

func syncUazapiMetaFromWebhook(ctx context.Context, deps Deps, inst *domain.WhatsAppInstance, raw json.RawMessage) {
	meta := ParseUazapiWebhookMeta(raw)
	if (meta.BaseURL != "" && inst.ExternalAPIURL == "") || (meta.Token != "" && inst.InstanceToken == "") {
		_ = deps.WhatsApp.UpdateInstanceExternalCredentials(ctx, inst.ID, meta.BaseURL, meta.Token)
		if inst.ExternalAPIURL == "" {
			inst.ExternalAPIURL = meta.BaseURL
		}
		if inst.InstanceToken == "" {
			inst.InstanceToken = meta.Token
		}
	}

	ownerBare := normalizeUazapiPhoneJID(meta.Owner)
	if ownerBare == "" {
		ownerBare = inst.OwnerJID
	}
	profName := meta.ProfileName
	profPic := meta.ProfilePicURL

	if meta.ConnStatus == "disconnected" || meta.ConnStatus == "hibernated" {
		wasOpen := strings.EqualFold(inst.ConnectionStatus, "OPEN")
		_ = deps.WhatsApp.UpdateInstanceStatus(ctx, inst.ID, "DISCONNECTED")
		wshub.PublishCustom(ctx, deps.Redis, inst.AccountID, "whatsapp_status", map[string]any{
			"instance_id": inst.ID,
			"status":      "DISCONNECTED",
		})
		if wasOpen {
			notifyWhatsAppStateChange(deps, inst, false)
		}
		return
	}

	if (profPic == "" || profName == "" || ownerBare == "") && inst.ExternalAPIURL != "" && inst.InstanceToken != "" {
		cli := uazapi.New(inst.ExternalAPIURL, inst.InstanceToken)
		if st, err := cli.GetStatus(ctx); err == nil && st != nil {
			if ownerBare == "" && st.OwnerJID != "" {
				ownerBare = NormalizeBareJID(st.OwnerJID)
			}
			if profName == "" && st.ProfileName != "" {
				profName = st.ProfileName
			}
			if profPic == "" && st.ProfilePicURL != "" {
				profPic = st.ProfilePicURL
			}
		}
	}

	needUpdate := inst.ConnectionStatus != "OPEN" ||
		(ownerBare != "" && ownerBare != inst.OwnerJID) ||
		(profName != "" && profName != inst.ProfileName) ||
		(profPic != "" && profPic != inst.ProfilePicURL)

	if ownerBare != "" {
		inst.OwnerJID = ownerBare
	}
	if needUpdate {
		wasOpen := strings.EqualFold(inst.ConnectionStatus, "OPEN")
		_ = deps.WhatsApp.UpdateInstanceOwnerAndProfile(ctx, inst.ID, "OPEN", ownerBare, profName, profPic)
		wshub.PublishCustom(ctx, deps.Redis, inst.AccountID, "whatsapp_status", map[string]any{
			"instance_id":     inst.ID,
			"status":          "OPEN",
			"owner_jid":       ownerBare,
			"profile_name":    profName,
			"profile_pic_url": profPic,
		})
		if !wasOpen {
			notifyWhatsAppStateChange(deps, inst, true)
		}
	}
}

func classifyInitialMediaStatus(deps Deps, m *ParsedWhatsAppMessage) (string, *time.Time) {
	if !m.HasMedia {
		return domain.MediaStatusNone, nil
	}
	maxBytes := maxAllowedMediaBytes(m.MessageType)
	if maxBytes > 0 && m.FileLength > maxBytes {
		return domain.MediaStatusSkippedSize, nil
	}
	if deps.Storage == nil || !deps.Storage.Enabled() {
		return domain.MediaStatusFailed, nil
	}
	retDays := deps.MediaRetentionDays
	if retDays <= 0 {
		retDays = 14
	}
	exp := m.Timestamp.AddDate(0, 0, retDays)
	return domain.MediaStatusPending, &exp
}

func SignMessageStreamIfReady(m *domain.WhatsAppMessage, publicAPIURL, jwtSecret string, accountID int64) {
	if m != nil && m.MediaStatus == domain.MediaStatusReady && m.MediaObjectKey != "" && publicAPIURL != "" && jwtSecret != "" {
		m.MediaStreamURL = storage.SignMediaURL(publicAPIURL, jwtSecret, accountID, m.ID, 2*time.Hour)
	}
}

// HandleWhatsAppLifecycleEvent processa eventos de conexão/desconexão e QR code.
// Retorna true se o evento foi tratado aqui.
func HandleWhatsAppLifecycleEvent(ctx context.Context, deps Deps, inst *domain.WhatsAppInstance, event string, data json.RawMessage) bool {
	switch event {
	case "Connected", "PairSuccess", "QRSuccess":
		handleEvolutionConnected(ctx, deps, inst, data)
		return true
	case "ProfileUpdated":
		handleEvolutionProfile(ctx, deps, inst, data)
		return true
	case "Disconnected", "LoggedOut", "ConnectFailure", "TemporaryBan":
		handleEvolutionDisconnectSignal(ctx, deps, inst, event, data)
		return true
	case "QRCode":
		var qr struct {
			Qrcode string `json:"qrcode"`
			Code   string `json:"code"`
			Count  int    `json:"count"`
		}
		if json.Unmarshal(data, &qr) == nil && qr.Qrcode != "" {
			wshub.PublishCustom(ctx, deps.Redis, inst.AccountID, "whatsapp_qr", map[string]any{
				"instance_id": inst.ID,
				"qrcode":      qr.Qrcode,
				"code":        qr.Code,
				"count":       qr.Count,
			})
		}
		return true
	case "QRTimeout":
		_ = deps.WhatsApp.UpdateInstanceStatus(ctx, inst.ID, "CLOSED")
		wshub.PublishCustom(ctx, deps.Redis, inst.AccountID, "whatsapp_status", map[string]any{
			"instance_id": inst.ID,
			"status":      "CLOSED",
			"event":       "QRTimeout",
		})
		return true
	}
	return false
}

