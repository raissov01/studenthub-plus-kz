package server

// Security review of internal/wabot (the WhatsApp bot, FEATURE_WHATSAPP), merged into routePolicies.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/me/whatsapp":              {"signed-in; own wa_links row only (RLS select): linked, linkedAt, the reminder switch; never the chat id", "no", "no (no input)", "whatsapp_private"},
		"POST /api/me/whatsapp/code":        {"signed-in (consented); replaces the student's open codes with one 7-character code (HMAC stored, 10 minutes, single use)", "yes (5/hour per user)", "no (no input)", "whatsapp_private"},
		"PUT /api/me/whatsapp":              {"signed-in; own binding only (409 when not linked)", "yes", "yes", "whatsapp_private"},
		"DELETE /api/me/whatsapp":           {"signed-in; removes the own binding, codes, dialog and pending deliveries", "yes", "no (no input)", "whatsapp_private"},
		"POST /api/auth/whatsapp/request":   {"anonymous (FEATURE_WA_SIGNUP; auth.Write: Origin + IP); the same answer whether the number has an account or not", "yes (3/hour and 6/day per number, 60/hour and 300/day per IP, WA_LOGIN_CODES_PER_DAY codes sent service-wide; 300 ms minimum time)", "yes (phone digits)", "whatsapp_private"},
		"POST /api/auth/whatsapp/verify":    {"anonymous (FEATURE_WA_SIGNUP); an 8-digit code sent to the WhatsApp number; one error for every failure; student and ambassador roles only", "yes (8 tries/15 min per number, 300/15 min per IP; the code burns after 5 wrong tries)", "yes (phone, 8 digits)", "whatsapp_private"},
		"POST /api/auth/whatsapp/link/peek": {"anonymous (FEATURE_WA_SIGNUP); holder of a one-time token: shows whose account it opens (name, last two digits), spends nothing", "yes (200/10 min per IP)", "yes (43-character token)", "whatsapp_private"},
		"POST /api/auth/whatsapp/link/code": {"anonymous (FEATURE_WA_SIGNUP); holder of a one-time token: the bot sends an 8-digit confirmation code to the account's own chat (HMAC stored, 5 minutes, 3 sends per link, 60 s apart)", "yes (200/10 min per IP, 3 per link)", "yes (43-character token)", "whatsapp_private"},
		"POST /api/auth/whatsapp/link":      {"anonymous (FEATURE_WA_SIGNUP); token plus the confirmation code seen only in the bound WhatsApp chat, spent together atomically (5 wrong codes burn the link); another account's session is replaced only with replace=true", "yes (200/10 min per IP)", "yes (token, 8 digits)", "whatsapp_private"},
		"GET /api/admin/whatsapp":           {"admin; kill switch state and blocked group hashes (no phone numbers, no messages)", "no", "no (no input)", "whatsapp"},
		"PUT /api/admin/whatsapp":           {"admin; kill switch / group block list, audited (audit_log whatsapp_control)", "yes", "yes", "whatsapp"},
		"POST /api/internal/wa/message":     {"wabot container (shared secret WA_BOT_SECRET in a header, constant-time; 404 through the public proxy)", "yes (per sender, group, chat and bot-wide daily budgets)", "yes (6 MB JSON envelope; private documents at most 4 MB)", "whatsapp"},
		"POST /api/internal/wa/gone":        {"wabot container (shared secret WA_BOT_SECRET in a header, constant-time; 404 through the public proxy)", "no", "yes", "whatsapp"},
		"POST /api/internal/wa/outbox/ack":  {"wabot container (shared secret WA_BOT_SECRET in a header, constant-time; 404 through the public proxy)", "no", "yes (at most 100 ids)", "whatsapp"},
		"POST /api/internal/wa/outbox":      {"wabot container (shared secret WA_BOT_SECRET in a header, constant-time; 404 through the public proxy)", "no (hands out at most 30 queued messages per call)", "no (no input)", "whatsapp"},
	} {
		routePolicies[k] = v
	}
}
