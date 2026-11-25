package chat

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

// The one tool the chat has: prepare_certificate (a «справка по месту требования» through Platonus). The model only
// extracts {languages, orgName, region} from the student's message; the backend turns them into a DRAFT that the
// app shows as a confirmation card. Nothing is ever submitted from here: the card posts to
// POST /api/me/platonus/certificates with confirm:true, the same path as the form.

// CertTool reports, for a signed-in user, whether the Platonus features are on (enabled), whether the student has
// an active Platonus link (active) and any link at all (linked). Set by server glue; nil keeps the chat as it was.
var CertTool func(ctx context.Context, u *auth.User) (enabled, active, linked bool)

// CertDraft builds the draft from the tool arguments (never calls Platonus). Set by server glue.
var CertDraft func(u *auth.User, args json.RawMessage) (any, error)

const certToolName = "prepare_certificate"

var certTool = map[string]any{
	"type": "function",
	"function": map[string]any{
		"name": certToolName,
		"description": "Prepare (do not submit) a KATU «справка по месту требования / анықтама» request in Platonus for the signed-in student. " +
			"Call it when the student asks for a certificate from the place of study. The student reviews and confirms it in the app.",
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"languages": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"kz", "ru", "en"}},
					"description": "Document languages the student asked for; Kazakh is kz."},
				"orgName":   map[string]any{"type": "string", "description": "Where the certificate will be submitted (organisation name), as the student said it."},
				"region":    map[string]any{"type": "string", "description": "City or region of that organisation, if the student said it."},
				"serviceId": map[string]any{"type": "integer", "description": "Omit for the ordinary certificate of study. Never use it for applications that change the study plan or personal data, withdrawal or clearance sheets: tell the student to file those in Platonus or at the service centre."},
			},
			"required":             []string{"languages", "orgName"},
			"additionalProperties": false,
		},
	},
}

var certReady = map[string]string{
	"kk": "Анықтама өтінішінің жобасын дайындадым. Тексеріп, растаңыз: тек сіз растағаннан кейін Platonus-қа жіберіледі.",
	"ru": "Я подготовил черновик заявки на справку. Проверьте и подтвердите: в Platonus она уйдёт только после вашего подтверждения.",
}

type certInfo struct {
	enabled, offer, linked, signedIn bool
	u                                *auth.User
}

// currentUser resolves the signed-in user (tests replace it).
var currentUser = auth.Current

func certState(r *http.Request) certInfo {
	if CertTool == nil || CertDraft == nil {
		return certInfo{}
	}
	u := currentUser(r)
	if u == nil {
		enabled, _, _ := CertTool(r.Context(), nil)
		return certInfo{enabled: enabled}
	}
	enabled, active, linked := CertTool(r.Context(), u)
	return certInfo{enabled: enabled, offer: enabled && active, linked: linked, signedIn: true, u: u}
}

// prompt adds one sentence about certificates while the Platonus features are on; nothing otherwise.
func (c certInfo) prompt() string {
	switch {
	case !c.enabled:
		return ""
	case c.offer:
		return " The student's Platonus account is connected. When the student asks for a certificate from the place of study (справка по месту требования, анықтама), call " + certToolName +
			" with the document languages, the organisation and its city; never say it was submitted: the student confirms it in the app, then KATU issues it in a few minutes."
	case c.linked:
		return " If the student asks for a university certificate (справка, анықтама): their Platonus session has expired; tell them to sign in to Platonus again in Settings, then ask again here."
	}
	return " If the student asks for a university certificate (справка, анықтама): SIVA can prepare it after the student signs in and connects Platonus in Settings; do not invent another procedure."
}

func (c certInfo) draft(args json.RawMessage) (any, error) { return CertDraft(c.u, args) }
