package handlers

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type originalSaleMeta struct {
	OrderID     string
	ContentID   string
	ContentName string
	ContentType string
	SourceURL   string
	NumItems    *int
}

func (h *AdminSalesConfirmation) loadOriginalSaleMeta(ctx context.Context, accountID int64, eventID string) originalSaleMeta {
	meta := originalSaleMeta{OrderID: extractOrderIDFromEventID(eventID)}
	if h.sentEventsRepo == nil || eventID == "" {
		return meta
	}
	inputs, err := h.sentEventsRepo.FindInputsByEventIDs(ctx, accountID, []string{eventID})
	if err != nil || len(inputs) == 0 {
		return meta
	}
	raw := inputs[eventID]
	if len(raw) == 0 {
		return meta
	}
	var orig domain.SendEventInput
	if err := json.Unmarshal(raw, &orig); err != nil {
		return meta
	}
	if orig.OrderID != "" {
		meta.OrderID = strings.TrimSpace(orig.OrderID)
	}
	meta.ContentID = strings.TrimSpace(orig.ContentID)
	meta.ContentName = strings.TrimSpace(orig.ContentName)
	meta.ContentType = strings.TrimSpace(orig.ContentType)
	meta.SourceURL = strings.TrimSpace(orig.SourceURL)
	meta.NumItems = orig.NumItems
	return meta
}

func extractOrderIDFromEventID(eventID string) string {
	id := strings.TrimSpace(eventID)
	for _, prefix := range []string{"pur_tray_pix_", "tray_pix_", "pur_nuvem_pix_", "nuvem_pix_", "pur_shopify_pix_", "shopify_pix_", "pur_addpaymentinfo:", "addpaymentinfo:"} {
		if strings.HasPrefix(id, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(id, prefix))
		}
	}
	return ""
}

func (h *AdminSalesConfirmation) resolveConfirmationAttribution(
	ctx context.Context,
	effAccountID int64,
	pixel *domain.Pixel,
	user *domain.TrackedUser,
) (sourceURL, actionSource, msgChannel, ctwaClid, pageID string) {
	sourceURL = util.FirstNonEmpty(user.URL, user.FirstURL)
	actionSource = "website"
	if user.CtwaClid != "" && user.FBC == "" && h.whatsappRepo != nil {
		pageID = h.whatsappRepo.FindPageIDByCtwaClid(ctx, effAccountID, user.CtwaClid)
		if pageID == "" && user.ID > 0 {
			pageID = h.whatsappRepo.FindPageIDByTrackedUserID(ctx, effAccountID, user.ID)
		}
		if pageID == "" && h.metaAccRepo != nil && pixel != nil && pixel.MetaAccountID != nil && *pixel.MetaAccountID > 0 {
			if mAcc, merr := h.metaAccRepo.FindByID(ctx, *pixel.MetaAccountID); merr == nil && mAcc != nil && mAcc.AccountID == effAccountID && mAcc.Enabled && mAcc.IsConnected() {
				pageID = mAcc.DefaultPageID
			}
		}
		if pageID != "" {
			actionSource = "business_messaging"
			msgChannel = "whatsapp"
			ctwaClid = user.CtwaClid
			sourceURL = ""
		}
	}
	if actionSource == "website" && sourceURL == "" {
		actionSource = "system_generated"
	}
	return sourceURL, actionSource, msgChannel, ctwaClid, pageID
}
