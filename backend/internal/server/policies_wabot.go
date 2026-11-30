package server

// Security review of internal/wabot (the WhatsApp bot, FEATURE_WHATSAPP), merged into routePolicies.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/me/whatsapp":             {"signed-in; own wa_links row only (RLS select): linked, linkedAt, the reminder switch; never the chat id", "no", "no (no input)", "whatsapp_private"},
		"POST /api/me/whatsapp/code":       {"signed-in (consented); replaces the student's open codes with one 7-character code (HMAC stored, 10 minutes, single use)", "yes (5/hour per user)", "no (no input)", "whatsapp_private"},
		"PUT /api/me/whatsapp":             {"signed-in; own binding only (409 when not linked)", "yes", "yes", "whatsapp_private"},
		"DELETE /api/me/whatsapp":          {"signed-in; removes the own binding, codes, dialog and pending deliveries", "yes", "no (no input)", "whatsapp_private"},
		"GET /api/admin/whatsapp":          {"admin; kill switch state and blocked group hashes (no phone numbers, no messages)", "no", "no (no input)", "whatsapp"},
		"PUT /api/admin/whatsapp":          {"admin; kill switch / group block list, audited (audit_log whatsapp_control)", "yes", "yes", "whatsapp"},
		"POST /api/internal/wa/message":    {"wabot container (shared secret WA_BOT_SECRET in a header, constant-time; 404 through the public proxy)", "yes (per sender, group, chat and bot-wide daily budgets)", "yes (6 MB JSON envelope; private documents at most 4 MB)", "whatsapp"},
		"POST /api/internal/wa/gone":       {"wabot container (shared secret WA_BOT_SECRET in a header, constant-time; 404 through the public proxy)", "no", "yes", "whatsapp"},
		"POST /api/internal/wa/outbox/ack": {"wabot container (shared secret WA_BOT_SECRET in a header, constant-time; 404 through the public proxy)", "no", "yes (at most 100 ids)", "whatsapp"},
		"POST /api/internal/wa/outbox":     {"wabot container (shared secret WA_BOT_SECRET in a header, constant-time; 404 through the public proxy)", "no (hands out at most 30 queued messages per call)", "no (no input)", "whatsapp"},
	} {
		routePolicies[k] = v
	}
}
