//nolint:gosmopolitan // the zh rows are the subscriber-mail copy under test
package statussubscribers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statussubscribers"
	"github.com/fclairamb/solidping/server/internal/i18n"
)

// setPageLanguage stores lang in the status page's language column. nil
// leaves the column as a new page has it: NULL.
func setPageLanguage(t *testing.T, s *subSetup, lang *string) {
	t.Helper()

	if lang == nil {
		return
	}

	require.NoError(t, s.dbSvc.UpdateStatusPage(t.Context(), s.page.UID, &models.StatusPageUpdate{Language: lang}))
}

// notifyOne publishes one update of the given shape to a single confirmed
// subscriber and returns the mail it received.
func notifyOne(t *testing.T, s *subSetup, kind string, incidentUID *string, priorUpdates int) *capturedMail {
	t.Helper()

	sender := &fakeSender{}
	link := "https://status.example.com/s/acme/acme-status"
	statussubscribers.NewNotifier(
		s.dbSvc, sender, testFormatter(t), "https://status.example.com", nil, nil, nil, testTokenSecret,
	).NotifyStatusUpdate(t.Context(), statussubscribers.UpdateEventFor(
		s.page.UID, incidentUID, kind, "API outage", "We are on it.", &link, "Acme Status", priorUpdates))

	msgs := sender.sent()
	require.Len(t, msgs, 1)

	return &capturedMail{
		subject: msgs[0].Subject, html: msgs[0].HTML, text: msgs[0].Text,
		locale: msgs[0].Locale, timezone: msgs[0].Timezone,
	}
}

type capturedMail struct {
	subject, html, text, locale, timezone string
}

// subscriberCopy is what each language must show, for one kind of update.
type subscriberCopy struct {
	subject, reason, unsubscribeLine, moreInfo string
}

func TestSubscriberUpdateMailFollowsThePageLanguage(t *testing.T) {
	t.Parallel()

	// The banner per kind and language, then the lines every update carries.
	labels := map[string]map[string]string{
		"opened": {
			"en": "New incident", "fr": "Nouvel incident", "de": "Neue Störung",
			"es": "Nueva incidencia", "zh": "新故障",
			i18n.LangPortugueseBR: "Novo incidente", i18n.LangPortuguesePT: "Novo incidente",
			i18n.LangRussian:   "Новый инцидент",
			i18n.LangPolish:    "Nowy incydent",
			i18n.LangJapanese:  "新しいインシデント",
			i18n.LangKorean:    "새 인시던트",
			i18n.LangItalian:   "Nuovo incidente",
			i18n.LangUkrainian: "Новий інцидент",
		},
		"update": {
			"en": "Status update", "fr": "Mise à jour", "de": "Status-Update",
			"es": "Actualización de estado", "zh": "状态更新",
			i18n.LangPortugueseBR: "Atualização de status", i18n.LangPortuguesePT: "Atualização de estado",
			i18n.LangRussian:   "Обновление статуса",
			i18n.LangPolish:    "Aktualizacja statusu",
			i18n.LangJapanese:  "ステータス更新",
			i18n.LangKorean:    "상태 업데이트",
			i18n.LangItalian:   "Aggiornamento di stato",
			i18n.LangUkrainian: "Оновлення статусу",
		},
		"resolved": {
			"en": "Resolved", "fr": "Résolu", "de": "Behoben",
			"es": "Resuelto", "zh": "已解决",
			i18n.LangPortugueseBR: "Resolvido", i18n.LangPortuguesePT: "Resolvido",
			i18n.LangRussian:   "Устранено",
			i18n.LangPolish:    "Rozwiązany",
			i18n.LangJapanese:  "解決済み",
			i18n.LangKorean:    "해결됨",
			i18n.LangItalian:   "Risolto",
			i18n.LangUkrainian: "Вирішено",
		},
	}
	common := map[string]subscriberCopy{
		"en": {
			subject: "Acme Status: API outage", reason: "You're receiving this because you subscribed to Acme Status.",
			unsubscribeLine: "Unsubscribe: https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo:        "More information: https://status.example.com/s/acme/acme-status",
		},
		"fr": {
			subject: "Acme Status : API outage",
			reason:  "Vous recevez cet e-mail dans le cadre de votre abonnement à Acme Status.",
			unsubscribeLine: "Se désabonner : " +
				"https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo: "Plus d'informations : https://status.example.com/s/acme/acme-status",
		},
		"de": {
			subject: "Acme Status: API outage", reason: "Sie erhalten diese E-Mail, weil Sie Acme Status abonniert haben.",
			unsubscribeLine: "Abbestellen: https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo:        "Weitere Informationen: https://status.example.com/s/acme/acme-status",
		},
		"es": {
			subject: "Acme Status: API outage", reason: "Recibes este correo porque te suscribiste a Acme Status.",
			unsubscribeLine: "Cancelar la suscripción: " +
				"https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo: "Más información: https://status.example.com/s/acme/acme-status",
		},
		"zh": {
			subject: "Acme Status：API outage", reason: "你收到这封邮件，是因为你订阅了 Acme Status。",
			unsubscribeLine: "退订：https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo:        "更多信息：https://status.example.com/s/acme/acme-status",
		},
		i18n.LangPortugueseBR: {
			subject: "Acme Status: API outage",
			reason:  "Você está recebendo este e-mail porque assinou as atualizações de Acme Status.",
			unsubscribeLine: "Cancelar a assinatura: " +
				"https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo: "Mais informações: https://status.example.com/s/acme/acme-status",
		},
		i18n.LangPortuguesePT: {
			subject: "Acme Status: API outage", reason: "Recebe este e-mail porque subscreveu as atualizações de Acme Status.",
			unsubscribeLine: "Cancelar a subscrição: " +
				"https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo: "Mais informações: https://status.example.com/s/acme/acme-status",
		},
		i18n.LangRussian: {
			subject: "Acme Status: API outage",
			reason:  "Вы получаете это письмо, потому что подписались на обновления Acme Status.",
			unsubscribeLine: "Отказаться от рассылки: " +
				"https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo: "Подробнее: https://status.example.com/s/acme/acme-status",
		},
		i18n.LangPolish: {
			subject: "Acme Status: API outage",
			reason:  "Otrzymujesz tę wiadomość, ponieważ subskrybujesz Acme Status.",
			unsubscribeLine: "Anuluj subskrypcję: " +
				"https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo: "Więcej informacji: https://status.example.com/s/acme/acme-status",
		},
		i18n.LangJapanese: {
			subject: "Acme Status: API outage", reason: "これは、Acme Status を購読しているためです。",
			unsubscribeLine: "配信停止：https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo:        "詳細情報：https://status.example.com/s/acme/acme-status",
		},
		i18n.LangKorean: {
			subject: "Acme Status: API outage", reason: "Acme Status을(를) 구독했기 때문에 이 메일을 받았습니다.",
			unsubscribeLine: "구독 해지: " +
				"https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo: "자세한 정보: https://status.example.com/s/acme/acme-status",
		},
		i18n.LangItalian: {
			subject: "Acme Status: API outage",
			reason:  "Ricevi questa email perché ti sei iscritto a Acme Status.",
			unsubscribeLine: "Annulla l'iscrizione: " +
				"https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo: "Maggiori informazioni: https://status.example.com/s/acme/acme-status",
		},
		i18n.LangUkrainian: {
			subject: "Acme Status: API outage",
			reason:  "Ви отримуєте це повідомлення, тому що підписалися на Acme Status.",
			unsubscribeLine: "Відписатися: " +
				"https://status.example.com/api/v1/public/status-subscribers/unsubscribe?token=",
			moreInfo: "Докладніше: https://status.example.com/s/acme/acme-status",
		},
	}
	incidentUID := "incident-1"
	kinds := []struct {
		name         string
		kind         string
		priorUpdates int
	}{
		{"opened", string(models.StatusUpdateKindInvestigating), 0},
		{"update", string(models.StatusUpdateKindMonitoring), 2},
		{"resolved", string(models.StatusUpdateKindResolved), 3},
	}

	for _, kind := range kinds {
		for _, lang := range i18n.Supported() {
			t.Run(kind.name+"/"+lang, func(t *testing.T) {
				t.Parallel()
				r := require.New(t)

				s := newSubSetup(t)
				setPageLanguage(t, s, &lang)
				confirmedSubscriber(t, s, "reader@example.com")

				mail := notifyOne(t, s, kind.kind, &incidentUID, kind.priorUpdates)
				want := common[lang]
				label := labels[kind.name][lang]

				r.Equal(want.subject, mail.subject)
				r.Equal(lang, mail.locale)
				r.Equal("UTC", mail.timezone, "a status page has no timezone")
				r.Contains(mail.html, `<html lang="`+lang+`">`)
				r.Contains(mail.html, `<p class="eyebrow"`)
				r.Contains(mail.html, ">"+label+"</p>")
				r.Contains(mail.text, label+"\n\nAPI outage\n")
				r.Contains(mail.text, want.reason)
				r.Contains(mail.text, want.unsubscribeLine)
				r.Contains(mail.text, want.moreInfo)
			})
		}
	}
}

func TestSubscriberMailWithAnUnsupportedOrUnsetPageLanguageIsEnglish(t *testing.T) {
	t.Parallel()

	swedish, regional, empty := "sv", "fr-CA", ""

	cases := []struct {
		name     string
		language *string
		want     string
	}{
		{"null", nil, "en"},
		{"empty", &empty, "en"},
		{"unsupported", &swedish, "en"},
		{"a regional tag is its language", &regional, "fr"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			s := newSubSetup(t)
			setPageLanguage(t, s, tc.language)
			confirmedSubscriber(t, s, "reader@example.com")

			mail := notifyOne(t, s, string(models.StatusUpdateKindResolved), nil, 1)
			r.Equal(tc.want, mail.locale)
			r.Contains(mail.html, `<html lang="`+tc.want+`">`)
		})
	}
}

// TestSubscriberMailPrefersTheReadersAccount: a subscriber whose address is a
// SolidPing account reads their own language and zone (spec decision 6); the
// page's language is only the hint for everyone else.
func TestSubscriberMailPrefersTheReadersAccount(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	s := newSubSetup(t)
	french := "fr"
	setPageLanguage(t, s, &french)

	user := models.NewUser("member@example.com")
	user.Preferences = &models.UserPreferences{Locale: "de", Timezone: "Europe/Berlin"}
	r.NoError(s.dbSvc.CreateUser(t.Context(), user))

	confirmedSubscriber(t, s, "member@example.com")
	confirmedSubscriber(t, s, "stranger@example.com")

	sender := &fakeSender{}
	statussubscribers.NewNotifier(
		s.dbSvc, sender, testFormatter(t), "https://status.example.com", nil, nil, nil, testTokenSecret,
	).NotifyStatusUpdate(t.Context(), statussubscribers.UpdateEventFor(
		s.page.UID, nil, string(models.StatusUpdateKindResolved), "All clear", "Done.", nil, "Acme Status", 1))

	byAddress := map[string]string{}
	for _, msg := range sender.sent() {
		byAddress[msg.Recipients.To[0]] = msg.Locale + "/" + msg.Timezone
	}

	r.Equal(map[string]string{
		"member@example.com":   "de/Europe/Berlin",
		"stranger@example.com": "fr/UTC",
	}, byAddress)
}

func TestSubscriberConfirmMailFollowsThePageLanguage(t *testing.T) {
	t.Parallel()

	want := map[string]struct{ subject, heading, button string }{
		"en": {"Confirm your subscription to Acme Status", "Confirm your subscription", "Confirm subscription"},
		"fr": {"Confirmez votre abonnement à Acme Status", "Confirmez votre abonnement", "Confirmer l&#39;abonnement"},
		"de": {"Bestätigen Sie Ihr Abonnement für Acme Status", "Bestätigen Sie Ihr Abonnement", "Abonnement bestätigen"},
		"es": {"Confirma tu suscripción a Acme Status", "Confirma tu suscripción", "Confirmar suscripción"},
		"zh": {"确认订阅 Acme Status", "确认你的订阅", "确认订阅"},
		i18n.LangPortugueseBR: {
			"Confirme sua assinatura de atualizações de Acme Status",
			"Confirme sua assinatura",
			"Confirmar assinatura",
		},
		i18n.LangPortuguesePT: {
			"Confirme a subscrição das atualizações de Acme Status",
			"Confirme a subscrição",
			"Confirmar subscrição",
		},
		i18n.LangRussian: {
			"Подтвердите подписку на Acme Status",
			"Подтвердите подписку",
			"Подтвердить подписку",
		},
		i18n.LangPolish: {
			"Potwierdź subskrypcję Acme Status",
			"Potwierdź swoją subskrypcję",
			"Potwierdź subskrypcję",
		},
		i18n.LangJapanese: {
			"Acme Status の購読を確認してください",
			"購読の確認",
			"購読を確認",
		},
		i18n.LangKorean: {
			"Acme Status 구독 확인",
			"구독 확인",
			"구독 확인",
		},
		i18n.LangItalian: {
			"Conferma la tua iscrizione a Acme Status",
			"Conferma la tua iscrizione",
			"Conferma l&#39;iscrizione",
		},
		i18n.LangUkrainian: {
			"Підтвердьте свою підписку на Acme Status",
			"Підтвердьте свою підписку",
			"Підтвердити підписку",
		},
	}

	for _, lang := range i18n.Supported() {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			h := newHandlerSetup(t)
			setPageLanguage(t, h.subSetup, &lang)

			rec := h.do(t, http.MethodPost,
				"/api/v1/orgs/"+h.org.Slug+"/status-pages/"+h.page.UID+"/subscribers",
				map[string]any{"email": "visitor@example.com"})
			r.Equal(http.StatusAccepted, rec.Code)

			msgs := h.sender.sent()
			r.Len(msgs, 1)
			r.Equal(want[lang].subject, msgs[0].Subject)
			r.Equal(lang, msgs[0].Locale)
			r.Contains(msgs[0].HTML, `<html lang="`+lang+`">`)
			r.Contains(msgs[0].HTML, want[lang].heading+"</h1>")
			r.Contains(msgs[0].HTML, want[lang].button+"</a>")
			r.Contains(msgs[0].HTML, "<strong>Acme Status</strong>")
			r.True(strings.HasPrefix(msgs[0].Text, want[lang].subject+"\n\n"),
				"the text part opens with the subject line: %q", msgs[0].Text)
		})
	}
}

func TestSubscriberLandingPagesFollowThePageLanguage(t *testing.T) {
	t.Parallel()

	want := map[string]struct{ confirmed, unsubscribed, back string }{
		"en": {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Subscription confirmed</h1>" +
				"<p>You&#39;re now subscribed to updates for Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Unsubscribed</h1>" +
				"<p>You will no longer receive updates for Acme Status.</p>",
			"Back to the status page",
		},
		"fr": {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Abonnement confirmé</h1>" +
				"<p>Vous recevrez désormais les mises à jour concernant Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Désabonnement confirmé</h1>" +
				"<p>Vous ne recevrez plus les mises à jour concernant Acme Status.</p>",
			"Retour à la page de statut",
		},
		"de": {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Abonnement bestätigt</h1>" +
				"<p>Ab sofort erhalten Sie Updates zu Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Abmeldung bestätigt</h1>" +
				"<p>Sie erhalten keine Updates mehr zu Acme Status.</p>",
			"Zurück zur Statusseite",
		},
		"es": {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Suscripción confirmada</h1>" +
				"<p>A partir de ahora recibirás las actualizaciones de Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Suscripción cancelada</h1>" +
				"<p>Ya no recibirás actualizaciones de Acme Status.</p>",
			"Volver a la página de estado",
		},
		"zh": {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">订阅已确认</h1>" +
				"<p>你现在已订阅 Acme Status 的更新。</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">已退订</h1>" +
				"<p>你将不再收到 Acme Status 的更新。</p>",
			"返回状态页",
		},
		i18n.LangPortugueseBR: {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Assinatura confirmada</h1>" +
				"<p>A partir de agora você receberá as atualizações de Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Assinatura cancelada</h1>" +
				"<p>Você deixará de receber as atualizações de Acme Status.</p>",
			"Voltar para a página de status",
		},
		i18n.LangPortuguesePT: {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Subscrição confirmada</h1>" +
				"<p>A partir de agora receberá as atualizações de Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Subscrição cancelada</h1>" +
				"<p>Deixará de receber as atualizações de Acme Status.</p>",
			"Voltar à página de estado",
		},
		i18n.LangRussian: {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Подписка подтверждена</h1>" +
				"<p>Теперь вы получаете обновления Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Вы отписаны</h1>" +
				"<p>Вы больше не будете получать обновления Acme Status.</p>",
			"Вернуться на страницу статуса",
		},
		i18n.LangPolish: {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Subskrypcja potwierdzona</h1>" +
				"<p>Subskrybujesz teraz aktualizacje dla Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Wypisano</h1>" +
				"<p>Nie będziesz już otrzymywać aktualizacji dla Acme Status.</p>",
			"Powrót do strony statusu",
		},
		i18n.LangJapanese: {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">購読が確認されました</h1>" +
				"<p>これで Acme Status の更新を購読しています。</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">解除しました</h1>" +
				"<p>Acme Status の更新はもう受け取りません。</p>",
			"ステータスページに戻る",
		},
		i18n.LangKorean: {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">구독 확인됨</h1>" +
				"<p>이제 Acme Status 업데이트를 구독 중입니다.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">구독 해지됨</h1>" +
				"<p>더 이상 Acme Status 업데이트를 받지 않습니다.</p>",
			"상태 페이지로 돌아가기",
		},
		i18n.LangItalian: {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Iscrizione confermata</h1>" +
				"<p>Ora sei iscritto agli aggiornamenti di Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Iscrizione annullata</h1>" +
				"<p>Non riceverai più gli aggiornamenti di Acme Status.</p>",
			"Torna alla pagina di stato",
		},
		i18n.LangUkrainian: {
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Підписку підтверджено</h1>" +
				"<p>Тепер ви підписані на оновлення сторінки Acme Status.</p>",
			"<h1 style=\"font-size:22px;color:#1a1a2e;\">Ви відписалися</h1>" +
				"<p>Ви більше не отримуватимете оновлення сторінки Acme Status.</p>",
			"Повернутися на сторінку статусу",
		},
	}

	for _, lang := range i18n.Supported() {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			h := newHandlerSetup(t)
			setPageLanguage(t, h.subSetup, &lang)
			res := h.subscribe(t, "land@example.com")

			confirmed := h.do(t, http.MethodGet,
				"/api/v1/public/status-subscribers/confirm?token="+res.Subscriber.ConfirmToken, nil)
			r.Equal(http.StatusOK, confirmed.Code)
			r.Contains(confirmed.Body.String(), `<html lang="`+lang+`">`)
			r.Contains(confirmed.Body.String(), want[lang].confirmed)
			r.Contains(confirmed.Body.String(), ">"+want[lang].back+"</a>")

			unsubscribed := h.do(t, http.MethodGet,
				"/api/v1/public/status-subscribers/unsubscribe?token="+res.Subscriber.UnsubscribeToken, nil)
			r.Equal(http.StatusOK, unsubscribed.Code)
			r.Contains(unsubscribed.Body.String(), `<html lang="`+lang+`">`)
			r.Contains(unsubscribed.Body.String(), want[lang].unsubscribed)
		})
	}
}

// getLanding requests a landing page with the given Accept-Language header
// ("" sends none).
func getLanding(t *testing.T, h *handlerSetup, path, acceptLanguage string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if acceptLanguage != "" {
		req.Header.Set("Accept-Language", acceptLanguage)
	}

	rec := httptest.NewRecorder()
	h.router.ServeHTTP(rec, req)

	return rec
}

const (
	confirmPath     = "/api/v1/public/status-subscribers/confirm?token="
	unsubscribePath = "/api/v1/public/status-subscribers/unsubscribe?token="
)

// TestSubscriberLandingPageWithAnUnsupportedOrUnsetPageLanguageIsEnglish: the
// page's language decides, normalized, and the browser's Accept-Language
// (German here) does not override a page that is known. The regional tag is
// the positive control.
func TestSubscriberLandingPageWithAnUnsupportedOrUnsetPageLanguageIsEnglish(t *testing.T) {
	t.Parallel()

	swedish, regional, empty := "sv", "fr-FR", ""

	cases := []struct {
		name                    string
		language                *string
		lang, confirmed, unsubd string
	}{
		{"null", nil, "en", "Subscription confirmed", "Unsubscribed"},
		{"empty", &empty, "en", "Subscription confirmed", "Unsubscribed"},
		{"unsupported", &swedish, "en", "Subscription confirmed", "Unsubscribed"},
		{"a regional tag is its language", &regional, "fr", "Abonnement confirmé", "Désabonnement confirmé"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			h := newHandlerSetup(t)
			setPageLanguage(t, h.subSetup, tc.language)
			res := h.subscribe(t, "land@example.com")

			confirmed := getLanding(t, h, confirmPath+res.Subscriber.ConfirmToken, "de")
			r.Equal(http.StatusOK, confirmed.Code)
			r.Contains(confirmed.Body.String(), `<html lang="`+tc.lang+`">`)
			r.Contains(confirmed.Body.String(), ">"+tc.confirmed+"</h1>")

			unsubscribed := getLanding(t, h, unsubscribePath+res.Subscriber.UnsubscribeToken, "de")
			r.Equal(http.StatusOK, unsubscribed.Code)
			r.Contains(unsubscribed.Body.String(), `<html lang="`+tc.lang+`">`)
			r.Contains(unsubscribed.Body.String(), ">"+tc.unsubd+"</h1>")
		})
	}
}

// TestSubscriberLandingPagesPreferTheReadersAccount: the links of a mail land
// on a page in the mail's language, so an account's own language wins over the
// page's there too. The stranger on the same page is the positive control.
func TestSubscriberLandingPagesPreferTheReadersAccount(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	h := newHandlerSetup(t)
	french := "fr"
	setPageLanguage(t, h.subSetup, &french)

	user := models.NewUser("member@example.com")
	user.Preferences = &models.UserPreferences{Locale: "de", Timezone: "Europe/Berlin"}
	r.NoError(h.dbSvc.CreateUser(t.Context(), user))

	rec := h.do(t, http.MethodPost,
		"/api/v1/orgs/"+h.org.Slug+"/status-pages/"+h.page.UID+"/subscribers",
		map[string]any{"email": "member@example.com"})
	r.Equal(http.StatusAccepted, rec.Code)
	r.Len(h.sender.sent(), 1)
	r.Equal("de", h.sender.sent()[0].Locale, "the confirm mail is German")

	member := h.subscribe(t, "member@example.com")
	stranger := h.subscribe(t, "stranger@example.com")

	confirmed := getLanding(t, h, confirmPath+member.Subscriber.ConfirmToken, "")
	r.Contains(confirmed.Body.String(), `<html lang="de">`)
	r.Contains(confirmed.Body.String(), "Abonnement bestätigt</h1>")

	unsubscribed := getLanding(t, h, unsubscribePath+member.Subscriber.UnsubscribeToken, "")
	r.Contains(unsubscribed.Body.String(), `<html lang="de">`)
	r.Contains(unsubscribed.Body.String(), "Abmeldung bestätigt</h1>")

	control := getLanding(t, h, confirmPath+stranger.Subscriber.ConfirmToken, "")
	r.Contains(control.Body.String(), `<html lang="fr">`)
	r.Contains(control.Body.String(), "Abonnement confirmé</h1>")
}

// TestSubscriberLandingPageOfAnUnknownLinkFollowsTheBrowser: a used, unknown or
// failed link names no page, so the browser's preferred supported language
// stands in, and English when it prefers none.
func TestSubscriberLandingPageOfAnUnknownLinkFollowsTheBrowser(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, acceptLanguage, lang, title string
	}{
		{"no header", "", "en", "Link expired"},
		{"unsupported", "sv-SE, sv;q=0.9", "en", "Link expired"},
		{"malformed", "fr;q=x", "en", "Link expired"},
		{"regional", "fr-CH, fr;q=0.9, en;q=0.8", "fr", "Lien expiré"},
		{"first supported by weight", "it, en;q=0.3, de;q=0.5", "it", "Link scaduto"},
		{"uk wins by weight", "uk-UA, uk;q=0.9, en;q=0.5", "uk", "Строк дії посилання минув"},
		{"a zero weight is a refusal", "fr;q=0, es;q=0.2", "es", "Enlace caducado"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			h := newHandlerSetup(t)
			rec := getLanding(t, h, confirmPath+"bogus", tc.acceptLanguage)
			r.Equal(http.StatusBadRequest, rec.Code)
			r.Contains(rec.Body.String(), `<html lang="`+tc.lang+`">`)
			r.Contains(rec.Body.String(), "<title>"+tc.title+"</title>")
			r.Contains(rec.Header().Values("Vary"), "Accept-Language")
		})
	}
}

// TestSubscriberLandingPageOfAUsedLinkFollowsTheBrowser: a second click on a
// confirm or unsubscribe link finds no subscriber any more, so its page no
// longer knows the status page's language: the browser's stands in, and
// without one the page is English. The first clicks are the positive control.
func TestSubscriberLandingPageOfAUsedLinkFollowsTheBrowser(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	h := newHandlerSetup(t)
	french := "fr"
	setPageLanguage(t, h.subSetup, &french)
	res := h.subscribe(t, "land@example.com")

	confirmed := getLanding(t, h, confirmPath+res.Subscriber.ConfirmToken, "")
	r.Contains(confirmed.Body.String(), `<html lang="fr">`)

	again := getLanding(t, h, confirmPath+res.Subscriber.ConfirmToken, "")
	r.Equal(http.StatusBadRequest, again.Code, "a used confirm link has no page any more")
	r.Contains(again.Body.String(), `<html lang="en">`)
	r.Contains(again.Body.String(), "<title>Link expired</title>")

	again = getLanding(t, h, confirmPath+res.Subscriber.ConfirmToken, "fr-FR,fr;q=0.9")
	r.Equal(http.StatusBadRequest, again.Code)
	r.Contains(again.Body.String(), `<html lang="fr">`)
	r.Contains(again.Body.String(), "<title>Lien expiré</title>")

	unsubscribed := getLanding(t, h, unsubscribePath+res.Subscriber.UnsubscribeToken, "")
	r.Contains(unsubscribed.Body.String(), "Désabonnement confirmé</h1>")

	again = getLanding(t, h, unsubscribePath+res.Subscriber.UnsubscribeToken, "es")
	r.Equal(http.StatusBadRequest, again.Code)
	r.Contains(again.Body.String(), `<html lang="es">`)
	r.Contains(again.Body.String(), "<title>Enlace caducado</title>")
}
