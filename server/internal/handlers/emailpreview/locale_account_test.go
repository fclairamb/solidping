//nolint:gosmopolitan // the zh rows are the account-email copy under test
package emailpreview

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n"
)

// Render tests of the account mail (registration, welcome, password-*,
// email-changed, invitation, membership_*) in every language, from the same
// fixtures the preview serves.

// accountTemplates is every template of the account group.
//
//nolint:gochecknoglobals // read-only test table.
var accountTemplates = []string{
	"registration.html", "account-exists.html", "welcome.html", "password-reset.html", "password-reset-sso.html",
	"password-changed.html", "email-changed.html", "device-token-created.html", "passkey-added.html", "totp-enabled.html",
	"totp-disabled.html",
	"two-factor-required.html",
	"discord-linked.html",
	"telegram-linked.html",
	"contact-added.html", "contact-verify-code.html",
	"invitation.html",
	"membership-request-new.html", "membership-request-decision.html",
}

const nbsp = " "

func renderAccount(t *testing.T, tmpl string, loc i18n.Locale, data any) (string, string, string) {
	t.Helper()

	formatter, err := email.NewFormatter()
	require.NoError(t, err)

	subject, html, text, err := formatter.Format(tmpl, loc, data)
	require.NoError(t, err, tmpl)

	return subject, html, text
}

func accountFixture(t *testing.T, tmpl string, loc i18n.Locale) map[string]any {
	t.Helper()

	data, ok := fixtureFor(tmpl, loc)
	require.True(t, ok, tmpl)

	return data
}

// requireNoMissingAccountKeys fails on any account.* key a render looked up
// and did not find (other namespaces belong to other groups' tests).
func requireNoMissingAccountKeys(t *testing.T) {
	t.Helper()

	for _, missing := range i18n.MissingKeys() {
		_, key, _ := strings.Cut(missing, ":")
		require.False(t, strings.HasPrefix(key, "account."), "missing catalog key %s", missing)
	}
}

// TestAccountMail_EveryLocale checks a translated subject and a translated
// sentence of the plaintext part of each template, in each language. English
// is pinned too: it must read as it did before the catalogs.
func TestAccountMail_EveryLocale(t *testing.T) {
	t.Parallel()

	type want struct{ subject, text string }

	cases := map[string]map[string]want{
		"registration.html": {
			i18n.LangUkrainian: {
				"Підтвердіть свій акаунт SolidPing",
				"Ви майже у цілі. Підтвердіть акаунт SolidPing, щоб завершити налаштування:",
			},
			i18n.LangEnglish: {"Confirm your SolidPing account", "This confirmation link expires in 3 days."},
			i18n.LangFrench: {
				"Confirmez votre compte SolidPing",
				"Ce lien de confirmation expire dans 3" + nbsp + "jours.",
			},
			i18n.LangGerman: {
				"Bestätigen Sie Ihr SolidPing-Konto",
				"Dieser Bestätigungslink läuft in 3" + nbsp + "Tagen ab.",
			},
			i18n.LangSpanish: {
				"Confirma tu cuenta de SolidPing",
				"Este enlace de confirmación caduca en 3" + nbsp + "días.",
			},
			i18n.LangItalian:      {"Conferma il tuo account SolidPing", "Questo link di conferma scade tra 3 giorni."},
			i18n.LangChinese:      {"确认你的 SolidPing 账户", "此确认链接将在 3 天 后过期。"},
			i18n.LangPortugueseBR: {"Confirme sua conta SolidPing", "Este link de confirmação expira em 3 dias."},
			i18n.LangPortuguesePT: {"Confirme a sua conta SolidPing", "Este link de confirmação expira em 3 dias."},
			i18n.LangRussian: {
				"Подтвердите аккаунт SolidPing",
				"Срок действия этой ссылки подтверждения истекает через 3 д.",
			},
			i18n.LangPolish: {
				"Potwierdź swoje konto SolidPing",
				"Ten link potwierdzający wygasa za 3 dni.",
			},
			i18n.LangJapanese: {
				"SolidPing アカウントの確認",
				"この確認リンクの有効期限は 3 日 です。",
			},
			i18n.LangKorean: {
				"SolidPing 계정 확인",
				"이 확인 링크는 3일 후 만료됩니다.",
			},
		},
		"account-exists.html": {
			i18n.LangEnglish: {
				"You already have a SolidPing account",
				"If this wasn't you, you can safely ignore this email. Your account and your password have not changed.",
			},
			i18n.LangFrench: {
				"Vous avez déjà un compte SolidPing",
				"Si ce n'était pas vous, vous pouvez ignorer cet e-mail. Votre compte et votre mot de passe n'ont pas changé.",
			},
			i18n.LangGerman: {
				"Sie haben bereits ein SolidPing-Konto",
				"Wenn Sie das nicht waren, können Sie diese E-Mail einfach ignorieren.",
			},
			i18n.LangSpanish: {
				"Ya tienes una cuenta de SolidPing",
				"Si no has sido tú, puedes ignorar este correo. Tu cuenta y tu contraseña no han cambiado.",
			},
			i18n.LangItalian: {
				"Hai già un account SolidPing",
				"Se non sei stato tu, puoi ignorare questa email senza problemi.",
			},
			i18n.LangChinese: {
				"你已有 SolidPing 账户",
				"如果不是你本人操作，可以放心忽略这封邮件。你的账户和密码没有变化。",
			},
			i18n.LangPortugueseBR: {
				"Você já tem uma conta SolidPing",
				"Se não foi você, pode ignorar este e-mail com segurança. Sua conta e sua senha não mudaram.",
			},
			i18n.LangPortuguesePT: {
				"Já tem uma conta SolidPing",
				"Se não foi o próprio, pode ignorar este e-mail com segurança.",
			},
			i18n.LangRussian: {
				"У вас уже есть аккаунт SolidPing",
				"Если это были не вы, можете спокойно проигнорировать это письмо. Ваш аккаунт и пароль не изменились.",
			},
			i18n.LangPolish: {
				"Masz już konto SolidPing",
				"Jeśli to nie Ty, możesz zignorować tę wiadomość. Twoje konto i hasło nie uległy zmianie.",
			},
			i18n.LangJapanese: {
				"SolidPing アカウントはすでに存在します",
				"お心当たりがない場合は、このメールは無視してかまいません。アカウントとパスワードは変更されていません。",
			},
			i18n.LangKorean: {
				"이미 SolidPing 계정이 있습니다",
				"본인이 아니라면 이 메일은 무시하셔도 됩니다. 계정과 비밀번호는 변경되지 않았습니다.",
			},
			i18n.LangUkrainian: {
				"У вас уже є акаунт SolidPing",
				"Якщо це були не ви, можете просто проігнорувати цей лист. Ваш акаунт і пароль не змінилися.",
			},
		},
		"welcome.html": {
			i18n.LangUkrainian: {
				"Вітаємо в SolidPing",
				"Дякуємо, що приєдналися до SolidPing. Ми допоможемо вам тримати свої сервіси в робочому стані й " +
					"одразу повідомимо, коли щось піде не так.",
			},
			i18n.LangEnglish: {"Welcome to SolidPing", "Open your dashboard: " + fixtureDashboardURL},
			i18n.LangFrench:  {"Bienvenue sur SolidPing", "Ouvrir mon tableau de bord : " + fixtureDashboardURL},
			i18n.LangGerman:  {"Willkommen bei SolidPing", "Dashboard öffnen: " + fixtureDashboardURL},
			i18n.LangSpanish: {"Bienvenido a SolidPing", "Abrir tu panel: " + fixtureDashboardURL},
			i18n.LangItalian: {"Benvenuto su SolidPing", "Apri il tuo cruscotto: " + fixtureDashboardURL},
			i18n.LangChinese: {"欢迎使用 SolidPing", "打开仪表盘：" + fixtureDashboardURL},
			i18n.LangPortugueseBR: {
				"Bem-vindo ao SolidPing",
				"Vamos ajudar você a manter seus serviços saudáveis e avisar no " +
					"momento em que algo der errado.", //nolint:misspell // Portuguese copy
			},
			i18n.LangPortuguesePT: {
				"Bem-vindo ao SolidPing",
				"Vamos ajudar a manter os seus serviços saudáveis e avisar no " +
					"momento em que algo falha.", //nolint:misspell // Portuguese copy
			},
			i18n.LangRussian: {
				"Добро пожаловать в SolidPing",
				"Мы поможем вам следить за работоспособностью ваших сервисов",
			},
			i18n.LangPolish: {
				"Witamy w SolidPing",
				"Dziękujemy za dołączenie do SolidPing. Pomożemy Ci dbać o kondycję usług " +
					"i poinformujemy w chwili, gdy coś pójdzie nie tak.",
			},
			i18n.LangJapanese: {
				"SolidPing へようこそ",
				"ダッシュボードを開く：" + fixtureDashboardURL,
			},
			i18n.LangKorean: {
				"SolidPing에 오신 것을 환영합니다",
				"대시보드 열기: " + fixtureDashboardURL,
			},
		},
		"password-reset.html": {
			i18n.LangUkrainian: {
				"Скиньте пароль SolidPing",
				"Ми отримали запит на скидання пароля SolidPing. Зробіть це тут:",
			},
			i18n.LangEnglish: {"Reset your SolidPing password", "This reset link expires in 1 hour."},
			i18n.LangFrench: {
				"Réinitialisez votre mot de passe SolidPing",
				"Ce lien de réinitialisation expire dans 1" + nbsp + "heure.",
			},
			i18n.LangGerman: {
				"Setzen Sie Ihr SolidPing-Passwort zurück",
				"Dieser Link läuft in 1" + nbsp + "Stunde ab.",
			},
			i18n.LangSpanish: {
				"Restablece tu contraseña de SolidPing",
				"Este enlace de restablecimiento caduca en 1" + nbsp + "hora.",
			},
			i18n.LangItalian:      {"Reimposta la password di SolidPing", "Questo link di reimpostazione scade tra 1 ora."},
			i18n.LangChinese:      {"重置你的 SolidPing 密码", "此重置链接将在 1 小时 后过期。"},
			i18n.LangPortugueseBR: {"Redefina sua senha do SolidPing", "Este link de redefinição expira em 1 hora."},
			i18n.LangPortuguesePT: {"Reponha a sua palavra-passe do SolidPing", "Este link de reposição expira em 1 hora."},
			i18n.LangRussian: {
				"Сброс пароля SolidPing",
				"Срок действия этой ссылки сброса истекает через 1 ч.",
			},
			i18n.LangPolish: {
				"Zresetuj hasło do SolidPing",
				"Ten link resetujący wygasa za 1 godz.",
			},
			i18n.LangJapanese: {
				"SolidPing のパスワードをリセット",
				"このリセットリンクの有効期限は 1 時間 です。",
			},
			i18n.LangKorean: {
				"SolidPing 비밀번호 재설정",
				"이 재설정 링크는 1시간 후 만료됩니다.",
			},
		},
		"password-reset-sso.html": {
			i18n.LangUkrainian: {
				"Скиньте пароль SolidPing",
				"Зазвичай ви входите в SolidPing через GitHub або Google. Можете продовжити користуватися цим " +
					"способом або встановити пароль тут:",
			},
			i18n.LangEnglish: {
				"Reset your SolidPing password",
				"You usually sign in to SolidPing with GitHub or Google.",
			},
			i18n.LangFrench: {
				"Réinitialisez votre mot de passe SolidPing",
				"Vous vous connectez habituellement à SolidPing avec GitHub ou Google.",
			},
			i18n.LangGerman: {
				"Setzen Sie Ihr SolidPing-Passwort zurück",
				"Normalerweise melden Sie sich bei SolidPing mit GitHub oder Google an.",
			},
			i18n.LangSpanish: {
				"Restablece tu contraseña de SolidPing",
				"Normalmente inicias sesión en SolidPing con GitHub o Google.",
			},
			i18n.LangItalian: {"Reimposta la password di SolidPing", "Di solito accedi a SolidPing con GitHub o Google."},
			i18n.LangChinese: {"重置你的 SolidPing 密码", "你通常使用 GitHub 或 Google 登录 SolidPing。"},
			i18n.LangPortugueseBR: {
				"Redefina sua senha do SolidPing",
				"Normalmente você entra no SolidPing com GitHub ou Google.",
			},
			i18n.LangPortuguesePT: {
				"Reponha a sua palavra-passe do SolidPing",
				"Normalmente, inicia sessão no SolidPing com GitHub ou Google.",
			},
			i18n.LangRussian: {
				"Сброс пароля SolidPing",
				"Обычно вы входите в SolidPing через GitHub или Google.",
			},
			i18n.LangPolish: {
				"Zresetuj hasło do SolidPing",
				"Zwykle logujesz się do SolidPing przez GitHub lub Google.",
			},
			i18n.LangJapanese: {
				"SolidPing のパスワードをリセット",
				"何も変更されず、引き続き GitHub または Google でサインインできます。",
			},
			i18n.LangKorean: {
				"SolidPing 비밀번호 재설정",
				"평소에는 GitHub 또는 Google으로 SolidPing에 로그인하십니다.",
			},
		},
		"password-changed.html": {
			i18n.LangUkrainian: {
				"Ваш пароль SolidPing змінено",
				"Це підтвердження того, що ваш пароль SolidPing було змінено 5 лип, 10:00 UTC.",
			},
			i18n.LangEnglish: {
				"Your SolidPing password was changed",
				"your SolidPing password was changed on Jul 5, 10:00 UTC.",
			},
			i18n.LangFrench:  {"Votre mot de passe SolidPing a été modifié", "a été modifié le 5 juil., 10:00 UTC."},
			i18n.LangGerman:  {"Ihr SolidPing-Passwort wurde geändert", "am 5. Juli, 10:00 UTC geändert wurde."},
			i18n.LangSpanish: {"Se ha cambiado tu contraseña de SolidPing", "se cambió el 5 jul, 10:00 UTC."},
			i18n.LangItalian: {
				"La password del tuo account SolidPing è stata cambiata",
				"è stata cambiata il 5 lug, 10:00 UTC.",
			},
			i18n.LangChinese: {"你的 SolidPing 密码已更改", "你的 SolidPing 密码已于 7月5日 10:00 UTC 更改。"},
			i18n.LangPortugueseBR: {
				"Sua senha do SolidPing foi alterada",
				"Esta é uma confirmação de que sua senha do SolidPing foi alterada em 5 jul, 10:00 UTC.",
			},
			i18n.LangPortuguesePT: {
				"A sua palavra-passe do SolidPing foi alterada",
				"Esta é uma confirmação de que a sua palavra-passe do SolidPing foi alterada em 5 jul, 10:00 UTC.",
			},
			i18n.LangRussian: {
				"Ваш пароль SolidPing изменён",
				"пароль вашего аккаунта SolidPing был изменён 5 июл., 10:00 UTC.",
			},
			i18n.LangPolish: {
				"Twoje hasło do SolidPing zostało zmienione",
				"To potwierdzenie zmiany hasła do SolidPing w dniu 5 lip, 10:00 UTC.",
			},
			i18n.LangJapanese: {
				"SolidPing のパスワードが変更されました",
				"7月5日 10:00 UTC に SolidPing のパスワードが変更されたことの確認です。",
			},
			i18n.LangKorean: {
				"SolidPing 비밀번호가 변경되었습니다",
				"SolidPing 비밀번호가 7월 5일 10:00 UTC에 변경되었음을 확인합니다.",
			},
		},
		"totp-disabled.html": {
			i18n.LangUkrainian: {
				"У вашому акаунті SolidPing вимкнено двофакторну автентифікацію",
				"5 лип, 10:00 UTC у вашому акаунті SolidPing вимкнено двофакторну автентифікацію. Під час входу " +
					"більше не потрібен код із застосунку автентифікації.",
			},
			i18n.LangEnglish: {
				"Two-factor authentication was turned off for your SolidPing account",
				"was turned off for your SolidPing account on Jul 5, 10:00 UTC.",
			},
			i18n.LangFrench: {
				"La double authentification a été désactivée sur votre compte SolidPing",
				"a été désactivée sur votre compte SolidPing le 5 juil., 10:00 UTC.",
			},
			i18n.LangGerman: {
				"Für Ihr SolidPing-Konto wurde die Zwei-Faktor-Authentifizierung deaktiviert",
				"am 5. Juli, 10:00 UTC die Zwei-Faktor-Authentifizierung deaktiviert",
			},
			i18n.LangSpanish: {
				"Se ha desactivado la verificación en dos pasos en tu cuenta de SolidPing",
				"El 5 jul, 10:00 UTC se desactivó la verificación en dos pasos",
			},
			i18n.LangItalian: {
				"L'autenticazione a due fattori è stata disattivata per il tuo account SolidPing",
				"Il 5 lug, 10:00 UTC è stata disattivata l'autenticazione a due fattori",
			},
			i18n.LangChinese: {"你的 SolidPing 账户已关闭双重验证", "你的 SolidPing 账户已于 7月5日 10:00 UTC 关闭双重验证。"},
			i18n.LangPortugueseBR: {
				"A autenticação de dois fatores foi desativada na sua conta SolidPing",
				"O login não pede mais um código de um aplicativo autenticador.",
			},
			i18n.LangPortuguesePT: {
				"A autenticação de dois fatores foi desativada na sua conta SolidPing",
				"O início de sessão deixa de pedir um código de uma aplicação autenticadora.",
			},
			i18n.LangRussian: {
				"Для вашего аккаунта SolidPing отключена двухфакторная аутентификация",
				"отключена двухфакторная аутентификация 5 июл., 10:00 UTC.",
			},
			i18n.LangPolish: {
				"Uwierzytelnianie dwuskładnikowe zostało wyłączone dla Twojego konta SolidPing",
				"Uwierzytelnianie dwuskładnikowe zostało wyłączone dla Twojego konta SolidPing w dniu 5 lip, 10:00 UTC.",
			},
			i18n.LangJapanese: {
				"SolidPing アカウントで二要素認証が無効になりました",
				"サインイン時に認証アプリの認証コードは求められなくなります。",
			},
			i18n.LangKorean: {
				"SolidPing 계정에서 2단계 인증이 꺼졌습니다",
				"7월 5일 10:00 UTC에 SolidPing 계정에서 2단계 인증이 꺼졌습니다.",
			},
		},
		"two-factor-required.html": {
			i18n.LangUkrainian: {
				"Acme тепер вимагає двофакторну автентифікацію",
				"Acme тепер вимагає двофакторну автентифікацію для всіх своїх учасників. Поки ви не налаштуєте " +
					"застосунок автентифікації або ключ доступу (passkey), ви не зможете користуватися цією організацією " +
					"на SolidPing.",
			},
			i18n.LangEnglish: {
				"Acme now requires two-factor authentication",
				"Acme now requires two-factor authentication for all its members.",
			},
			i18n.LangFrench: {
				"Acme exige désormais la double authentification",
				"Acme exige désormais la double authentification pour tous ses membres.",
			},
			i18n.LangGerman: {
				"Acme verlangt jetzt die Zwei-Faktor-Authentifizierung",
				"Acme verlangt jetzt die Zwei-Faktor-Authentifizierung für alle Mitglieder.",
			},
			i18n.LangSpanish: {
				"Acme ahora exige la verificación en dos pasos",
				"Acme ahora exige la verificación en dos pasos a todos sus miembros.",
			},
			i18n.LangItalian: {
				"Acme richiede ora l'autenticazione a due fattori",
				"richiede ora l'autenticazione a due fattori a tutti i suoi membri.",
			},
			i18n.LangChinese: {"Acme 现在要求开启双重验证", "Acme 现在要求所有成员开启双重验证。"},
			i18n.LangPortugueseBR: {
				"Acme agora exige autenticação de dois fatores",
				"A autenticação de dois fatores agora é obrigatória",
			},
			i18n.LangPortuguesePT: {
				"Acme passa a exigir autenticação de dois fatores",
				"A autenticação de dois fatores passa a ser obrigatória",
			},
			i18n.LangRussian: {
				"Acme теперь требует двухфакторную аутентификацию",
				"Acme теперь требует двухфакторную аутентификацию для всех своих участников.",
			},
			i18n.LangPolish: {
				"Acme wymaga teraz uwierzytelniania dwuskładnikowego",
				"Acme wymaga teraz uwierzytelniania dwuskładnikowego dla wszystkich członków.",
			},
			i18n.LangJapanese: {
				"Acme で二要素認証が必須になりました",
				"Acme はすべてのメンバーに二要素認証を要求するようになりました。",
			},
			i18n.LangKorean: {
				"Acme에서 이제 2단계 인증이 필요합니다",
				"Acme에서 이제 모든 멤버에게 2단계 인증을 요구합니다.",
			},
		},
		"totp-enabled.html": {
			i18n.LangUkrainian: {
				"У вашому акаунті SolidPing увімкнено двофакторну автентифікацію",
				"5 лип, 10:00 UTC у вашому акаунті SolidPing увімкнено двофакторну автентифікацію. Тепер під час " +
					"входу потрібен код із того застосунку автентифікації, з яким її налаштовано.",
			},
			i18n.LangEnglish: {
				"Two-factor authentication was turned on for your SolidPing account",
				"was turned on for your SolidPing account on Jul 5, 10:00 UTC.",
			},
			i18n.LangFrench: {
				"La double authentification a été activée sur votre compte SolidPing",
				"a été activée sur votre compte SolidPing le 5 juil., 10:00 UTC.",
			},
			i18n.LangGerman: {
				"Für Ihr SolidPing-Konto wurde die Zwei-Faktor-Authentifizierung aktiviert",
				"am 5. Juli, 10:00 UTC die Zwei-Faktor-Authentifizierung aktiviert",
			},
			i18n.LangSpanish: {
				"Se ha activado la verificación en dos pasos en tu cuenta de SolidPing",
				"El 5 jul, 10:00 UTC se activó la verificación en dos pasos",
			},
			i18n.LangItalian: {
				"L'autenticazione a due fattori è stata attivata per il tuo account SolidPing",
				"Il 5 lug, 10:00 UTC è stata attivata l'autenticazione a due fattori",
			},
			i18n.LangChinese: {"你的 SolidPing 账户已开启双重验证", "你的 SolidPing 账户已于 7月5日 10:00 UTC 开启双重验证。"},
			i18n.LangPortugueseBR: {
				"A autenticação de dois fatores foi ativada na sua conta SolidPing",
				"Agora o login pede um código do aplicativo autenticador com o qual ela foi configurada.",
			},
			i18n.LangPortuguesePT: {
				"A autenticação de dois fatores foi ativada na sua conta SolidPing",
				"O início de sessão passa a pedir um código da aplicação autenticadora com que foi configurada.",
			},
			i18n.LangRussian: {
				"Для вашего аккаунта SolidPing включена двухфакторная аутентификация",
				"включена двухфакторная аутентификация 5 июл., 10:00 UTC.",
			},
			i18n.LangPolish: {
				"Uwierzytelnianie dwuskładnikowe zostało włączone dla Twojego konta SolidPing",
				"Uwierzytelnianie dwuskładnikowe zostało włączone dla Twojego konta SolidPing w dniu 5 lip, 10:00 UTC.",
			},
			i18n.LangJapanese: {
				"SolidPing アカウントで二要素認証が有効になりました",
				"サインイン時には、設定に使用した認証アプリの認証コードが求められます。",
			},
			i18n.LangKorean: {
				"SolidPing 계정에 2단계 인증이 켜졌습니다",
				"7월 5일 10:00 UTC에 SolidPing 계정에 2단계 인증이 켜졌습니다.",
			},
		},
		"discord-linked.html": {
			i18n.LangUkrainian: {
				"До вашого акаунту SolidPing приєднано акаунт Discord",
				"5 лип, 10:00 UTC до вашого акаунту SolidPing приєднано акаунт Discord. Тепер вхід через Discord " +
					"відкриває ваш акаунт.",
			},
			i18n.LangEnglish: {
				"A Discord account was linked to your SolidPing account",
				"was linked to your SolidPing account on Jul 5, 10:00 UTC.",
			},
			i18n.LangFrench: {
				"Un compte Discord a été associé à votre compte SolidPing",
				"a été associé à votre compte SolidPing le 5 juil., 10:00 UTC.",
			},
			i18n.LangGerman: {
				"Mit Ihrem SolidPing-Konto wurde ein Discord-Konto verknüpft",
				"am 5. Juli, 10:00 UTC ein Discord-Konto verknüpft",
			},
			i18n.LangSpanish: {
				"Se ha vinculado una cuenta de Discord a tu cuenta de SolidPing",
				"El 5 jul, 10:00 UTC se vinculó una cuenta de Discord",
			},
			i18n.LangItalian: {
				"Un account Discord è stato collegato al tuo account SolidPing",
				"Il 5 lug, 10:00 UTC un account Discord è stato collegato",
			},
			i18n.LangChinese: {
				"有 Discord 账户关联到你的 SolidPing 账户",
				"一个 Discord 账户已于 7月5日 10:00 UTC 关联到你的 SolidPing 账户。",
			},
			i18n.LangPortugueseBR: {
				"Uma conta Discord foi vinculada à sua conta SolidPing",
				"Agora o login com Discord abre sua conta.",
			},
			i18n.LangPortuguesePT: {
				"Foi vinculada uma conta Discord à sua conta SolidPing",
				"O início de sessão com Discord abre agora a sua conta.",
			},
			i18n.LangRussian: {
				"К вашему аккаунту SolidPing привязан аккаунт Discord",
				"привязан аккаунт Discord 5 июл., 10:00 UTC.",
			},
			i18n.LangPolish: {
				"Konto Discord zostało powiązane z Twoim kontem SolidPing",
				"Konto Discord zostało powiązane z Twoim kontem SolidPing w dniu 5 lip, 10:00 UTC.",
			},
			i18n.LangJapanese: {
				"Discord アカウントが SolidPing アカウントに連携されました",
				"今後は Discord でのサインインでアカウントに入れます。",
			},
			i18n.LangKorean: {
				"Discord 계정이 SolidPing 계정에 연결되었습니다",
				"7월 5일 10:00 UTC에 Discord 계정이 SolidPing 계정에 연결되었습니다.",
			},
		},
		"telegram-linked.html": {
			i18n.LangUkrainian: {
				"До вашого акаунту SolidPing приєднано акаунт Telegram",
				"5 лип, 10:00 UTC до вашого акаунту SolidPing приєднано акаунт Telegram. Тепер вхід через Telegram " +
					"відкриває ваш акаунт.",
			},
			i18n.LangEnglish: {
				"A Telegram account was linked to your SolidPing account",
				"was linked to your SolidPing account on Jul 5, 10:00 UTC.",
			},
			i18n.LangFrench: {
				"Un compte Telegram a été associé à votre compte SolidPing",
				"a été associé à votre compte SolidPing le 5 juil., 10:00 UTC.",
			},
			i18n.LangGerman: {
				"Mit Ihrem SolidPing-Konto wurde ein Telegram-Konto verknüpft",
				"am 5. Juli, 10:00 UTC ein Telegram-Konto verknüpft",
			},
			i18n.LangSpanish: {
				"Se ha vinculado una cuenta de Telegram a tu cuenta de SolidPing",
				"El 5 jul, 10:00 UTC se vinculó una cuenta de Telegram",
			},
			i18n.LangItalian: {
				"Un account Telegram è stato collegato al tuo account SolidPing",
				"Il 5 lug, 10:00 UTC un account Telegram è stato collegato",
			},
			i18n.LangChinese: {
				"有 Telegram 账户关联到你的 SolidPing 账户",
				"一个 Telegram 账户已于 7月5日 10:00 UTC 关联到你的 SolidPing 账户。",
			},
			i18n.LangPortugueseBR: {
				"Uma conta Telegram foi vinculada à sua conta SolidPing",
				"Agora o login com Telegram abre sua conta.",
			},
			i18n.LangPortuguesePT: {
				"Foi vinculada uma conta Telegram à sua conta SolidPing",
				"O início de sessão com Telegram abre agora a sua conta.",
			},
			i18n.LangRussian: {
				"К вашему аккаунту SolidPing привязан аккаунт Telegram",
				"привязан аккаунт Telegram 5 июл., 10:00 UTC.",
			},
			i18n.LangPolish: {
				"Konto Telegram zostało powiązane z Twoim kontem SolidPing",
				"Konto Telegram zostało powiązane z Twoim kontem SolidPing w dniu 5 lip, 10:00 UTC.",
			},
			i18n.LangJapanese: {
				"Telegram アカウントが SolidPing アカウントに連携されました",
				"今後は Telegram でのサインインでアカウントに入れます。",
			},
			i18n.LangKorean: {
				"Telegram 계정이 SolidPing 계정에 연결되었습니다",
				"7월 5일 10:00 UTC에 Telegram 계정이 SolidPing 계정에 연결되었습니다.",
			},
		},
		"contact-added.html": {
			i18n.LangUkrainian: {
				"До вашого акаунту SolidPing додано спосіб сповіщення",
				"5 лип, 10:00 UTC до ваших способів сповіщення в Acme Corp додано oncall@acme.com.",
			},
			i18n.LangEnglish: {
				"A notification method was added to your SolidPing account",
				"On Jul 5, 10:00 UTC, oncall@acme.com was added to your notification methods in Acme Corp.",
			},
			i18n.LangFrench: {
				"Un moyen de notification a été ajouté à votre compte SolidPing",
				"Le 5 juil., 10:00 UTC, oncall@acme.com a été ajouté à vos moyens de notification dans Acme Corp.",
			},
			i18n.LangGerman: {
				"Ihrem SolidPing-Konto wurde eine Benachrichtigungsmethode hinzugefügt",
				"Am 5. Juli, 10:00 UTC wurde oncall@acme.com zu Ihren Benachrichtigungsmethoden in Acme Corp hinzugefügt.",
			},
			i18n.LangSpanish: {
				"Se ha añadido un método de notificación a tu cuenta de SolidPing",
				"El 5 jul, 10:00 UTC se añadió oncall@acme.com a tus métodos de notificación en Acme Corp.",
			},
			i18n.LangItalian: {
				"Un metodo di notifica è stato aggiunto al tuo account SolidPing",
				"Il 5 lug, 10:00 UTC è stato aggiunto oncall@acme.com ai tuoi metodi di notifica in Acme Corp.",
			},
			i18n.LangChinese: {
				"你的 SolidPing 账户新增了一种通知方式",
				"你于 7月5日 10:00 UTC 在 Acme Corp 中添加了通知方式 oncall@acme.com。",
			},
			i18n.LangPortugueseBR: {
				"Um método de notificação foi adicionado à sua conta SolidPing",
				"As páginas de incidentes desta organização agora também vão para lá.", //nolint:misspell // Portuguese copy
			},
			i18n.LangPortuguesePT: {
				"Foi adicionado um método de notificação à sua conta SolidPing",
				"As páginas de incidentes desta organização passam também a ir para lá.", //nolint:misspell // Portuguese copy
			},
			i18n.LangRussian: {
				"В ваш аккаунт SolidPing добавлен способ уведомления",
				"был добавлен oncall@acme.com.",
			},
			i18n.LangPolish: {
				"Dodano metodę powiadomień do Twojego konta SolidPing",
				"W dniu 5 lip, 10:00 UTC dodano oncall@acme.com do Twoich metod powiadomień w Acme Corp.",
			},
			i18n.LangJapanese: {
				"SolidPing アカウントに通知手段が追加されました",
				"この組織のインシデントページの通知もここに届きます。",
			},
			i18n.LangKorean: {
				"SolidPing 계정에 알림 방식이 추가되었습니다",
				"7월 5일 10:00 UTC에 oncall@acme.com이(가) Acme Corp의 알림 방식에 추가되었습니다.",
			},
		},
		"contact-verify-code.html": {
			i18n.LangUkrainian: {
				"Ваш код підтвердження SolidPing: 482913",
				"Акаунт SolidPing alice@acme.com попросив надсилати сповіщення про інциденти Acme Corp на цю адресу.",
			},
			i18n.LangEnglish: {
				"Your SolidPing verification code: 482913",
				"The SolidPing account alice@acme.com asked to receive the incident alerts of Acme Corp at this address.",
			},
			i18n.LangFrench: {
				"Votre code de vérification SolidPing : 482913",
				"Le compte SolidPing alice@acme.com a demandé à recevoir les alertes d'incident de Acme Corp à cette adresse.",
			},
			i18n.LangGerman: {
				"Ihr SolidPing-Bestätigungscode: 482913",
				"Das SolidPing-Konto alice@acme.com möchte die Incident-Alarme von Acme Corp an diese Adresse erhalten.",
			},
			i18n.LangSpanish: {
				"Tu código de verificación de SolidPing: 482913",
				"La cuenta de SolidPing alice@acme.com ha pedido recibir las alertas",
			},
			i18n.LangItalian: {
				"Il tuo codice di verifica SolidPing: 482913",
				"L'account SolidPing alice@acme.com ha chiesto di ricevere",
			},
			i18n.LangChinese: {"你的 SolidPing 验证码：482913", "请求在此地址接收 Acme Corp 的故障告警。"},
			i18n.LangPortugueseBR: {
				"Seu código de verificação do SolidPing: 482913",
				"Digite este código no SolidPing para confirmar:",
			},
			i18n.LangPortuguesePT: {
				"O seu código de verificação do SolidPing: 482913",
				"Introduza este código no SolidPing para confirmar:",
			},
			i18n.LangRussian: {
				"Ваш код подтверждения SolidPing: 482913",
				"Код действует 10 минут.",
			},
			i18n.LangPolish: {
				"Twój kod weryfikacyjny SolidPing: 482913",
				"Kod wygasa za 10 minut.",
			},
			i18n.LangJapanese: {
				"SolidPing の確認コード：482913",
				"コードの有効期限は 10 分です。",
			},
			i18n.LangKorean: {
				"SolidPing 인증 코드: 482913",
				"SolidPing 계정 alice@acme.com이(가) 이 주소로 Acme Corp의 인시던트 경고를 받도록 요청했습니다.",
			},
		},
		"passkey-added.html": {
			i18n.LangUkrainian: {
				"До вашого акаунту SolidPing додано ключ доступу (passkey)",
				"до вашого акаунту SolidPing додано ключ доступу (passkey) з назвою «iCloud Keychain»",
			},
			i18n.LangEnglish: {
				"A passkey was added to your SolidPing account",
				"It signs in to every organization of the account.",
			},
			i18n.LangFrench: {
				"Une clé d'accès a été ajoutée à votre compte SolidPing",
				"Une clé d'accès nommée « iCloud Keychain » a été ajoutée",
			},
			i18n.LangGerman: {
				"Ihrem SolidPing-Konto wurde ein Passkey hinzugefügt",
				"ein Passkey mit dem Namen „iCloud Keychain“ hinzugefügt",
			},
			i18n.LangSpanish: {
				"Se ha añadido una llave de acceso a tu cuenta de SolidPing",
				"una llave de acceso llamada «iCloud Keychain»",
			},
			i18n.LangItalian: {
				"Una chiave d'accesso è stata aggiunta al tuo account SolidPing",
				"una chiave d'accesso chiamata \"iCloud Keychain\"",
			},
			i18n.LangChinese: {
				"你的 SolidPing 账户新增了一个通行密钥",
				"一个名为“iCloud Keychain”的通行密钥已于 7月5日 10:00 UTC 添加到你的 SolidPing 账户。",
			},
			i18n.LangPortugueseBR: {
				"Uma chave de acesso foi adicionada à sua conta SolidPing",
				"Uma chave de acesso chamada \"iCloud Keychain\" foi adicionada à sua conta SolidPing em 5 jul, 10:00 UTC.",
			},
			i18n.LangPortuguesePT: {
				"Foi adicionada uma chave de acesso à sua conta SolidPing",
				"Uma chave de acesso chamada «iCloud Keychain» foi adicionada à sua conta SolidPing em 5 jul, 10:00 UTC.",
			},
			i18n.LangRussian: {
				"В ваш аккаунт SolidPing добавлен ключ доступа (passkey)",
				"был добавлен в ваш аккаунт SolidPing 5 июл., 10:00 UTC.",
			},
			i18n.LangPolish: {
				"Dodano klucz dostępu (passkey) do Twojego konta SolidPing",
				"Klucz dostępu o nazwie „iCloud Keychain” został dodany do Twojego konta SolidPing w dniu 5 lip, 10:00 UTC.",
			},
			i18n.LangJapanese: {
				"SolidPing アカウントにパスキーが追加されました",
				"アカウントのすべての組織にサインインできます。",
			},
			i18n.LangKorean: {
				"SolidPing 계정에 패스키가 추가되었습니다",
				"\"iCloud Keychain\"이라는 패스키가 7월 5일 10:00 UTC에 SolidPing 계정에 추가되었습니다.",
			},
		},
		"device-token-created.html": {
			i18n.LangUkrainian: {
				"До вашого акаунту SolidPing увійшли з пристрою",
				"Запит було відкрито з IP-адреси 203.0.113.7.",
			},
			i18n.LangEnglish: {
				"A device was signed in to your SolidPing account",
				"The request was opened from IP address 203.0.113.7.",
			},
			i18n.LangFrench: {
				"Un appareil s'est connecté à votre compte SolidPing", //nolint:misspell // French
				"La demande a été ouverte depuis l'adresse IP 203.0.113.7.",
			},
			i18n.LangGerman: {
				"Ein Gerät wurde bei Ihrem SolidPing-Konto angemeldet",
				"Die Anfrage wurde von der IP-Adresse 203.0.113.7 gestellt.",
			},
			i18n.LangSpanish: {
				"Se ha conectado un dispositivo a tu cuenta de SolidPing",
				"La solicitud se abrió desde la dirección IP 203.0.113.7.",
			},
			i18n.LangItalian: {
				"Un dispositivo ha eseguito l'accesso al tuo account SolidPing",
				"La richiesta è stata aperta dall'indirizzo IP 203.0.113.7.",
			},
			i18n.LangChinese: {"有设备登录了你的 SolidPing 账户", "请求来自 IP 地址 203.0.113.7。"},
			i18n.LangPortugueseBR: {
				"Um dispositivo foi conectado à sua conta SolidPing",
				"A solicitação foi aberta a partir do endereço IP 203.0.113.7.",
			},
			i18n.LangPortuguesePT: {
				"Um dispositivo iniciou sessão na sua conta SolidPing",
				"O pedido foi aberto a partir do endereço IP 203.0.113.7.",
			},
			i18n.LangRussian: {
				"В ваш аккаунт SolidPing выполнен вход с устройства",
				"получило API-токен для организации Acme Corp сроком на 90 дней.",
			},
			i18n.LangPolish: {
				"Urządzenie zalogowało się do Twojego konta SolidPing",
				"Aplikacja o nazwie „sp CLI on laptop” otrzymała token API dla organizacji Acme Corp, ważny przez 90 dni.",
			},
			i18n.LangJapanese: {
				"デバイスが SolidPing アカウントにサインインしました",
				"このリクエストは IP アドレス 203.0.113.7 から送信されました。",
			},
			i18n.LangKorean: {
				"기기가 SolidPing 계정에 로그인했습니다",
				"요청은 IP 주소 203.0.113.7에서 시작되었습니다.",
			},
		},
		"email-changed.html": {
			i18n.LangUkrainian: {
				"Адресу електронної пошти вашого акаунту SolidPing змінено",
				"Адресу електронної пошти вашого акаунту SolidPing змінено з alice@acme.com на alice@acme.org 5 лип, " +
					"10:00 UTC.",
			},
			i18n.LangEnglish: {
				"Your SolidPing email address was changed",
				"changed from alice@acme.com to alice@acme.org on Jul 5, 10:00 UTC.",
			},
			i18n.LangFrench: {
				"Votre adresse e-mail SolidPing a été modifiée",
				"remplacée par alice@acme.org le 5 juil., 10:00 UTC. L'ancienne adresse était alice@acme.com.",
			},
			i18n.LangGerman: {
				"Ihre SolidPing-E-Mail-Adresse wurde geändert",
				"am 5. Juli, 10:00 UTC von alice@acme.com in alice@acme.org geändert.",
			},
			i18n.LangSpanish: {
				"Se ha cambiado tu correo de SolidPing",
				"se cambió de alice@acme.com a alice@acme.org el 5 jul, 10:00 UTC.",
			},
			i18n.LangItalian: {
				"L'indirizzo email del tuo account SolidPing è stato cambiato",
				"è stato cambiato da alice@acme.com a alice@acme.org il 5 lug, 10:00 UTC.",
			},
			i18n.LangChinese:      {"你的 SolidPing 邮箱地址已更改", "从 alice@acme.com 更改为 alice@acme.org"},
			i18n.LangPortugueseBR: {"Seu endereço de e-mail do SolidPing foi alterado", "Agora você entra com alice@acme.org."},
			i18n.LangPortuguesePT: {
				"O seu endereço de e-mail do SolidPing foi alterado",
				"Agora inicia sessão com alice@acme.org.",
			},
			i18n.LangRussian: {
				"Адрес электронной почты вашего аккаунта SolidPing изменён",
				"был изменён с alice@acme.com на alice@acme.org 5 июл., 10:00 UTC.",
			},
			i18n.LangPolish: {
				"Twój adres e-mail w SolidPing został zmieniony", //nolint:misspell // Polish copy
				"Adres e-mail Twojego konta SolidPing został zmieniony z alice@acme.com " + //nolint:misspell // Polish copy
					"na alice@acme.org w dniu 5 lip, 10:00 UTC.",
			},
			i18n.LangJapanese: {
				"SolidPing のメールアドレスが変更されました",
				"現在は alice@acme.org でサインインしています。",
			},
			i18n.LangKorean: {
				"SolidPing 이메일 주소가 변경되었습니다",
				"7월 5일 10:00 UTC에 alice@acme.com에서 alice@acme.org(으)로 변경되었습니다.",
			},
		},
		"invitation.html": {
			i18n.LangUkrainian: {
				"Вас запрошено приєднатися до Acme Corp на SolidPing",
				"Alice Admin запросив вас приєднатися до Acme Corp на SolidPing як адміністратор.",
			},
			i18n.LangEnglish: {
				"You're invited to join Acme Corp on SolidPing",
				"Alice Admin has invited you to join Acme Corp on SolidPing as admin.",
			},
			i18n.LangFrench: {
				"Invitation à rejoindre Acme Corp sur SolidPing",
				"Alice Admin vous invite à rejoindre Acme Corp sur SolidPing en tant qu'administrateur.",
			},
			i18n.LangGerman: {
				"Einladung zu Acme Corp bei SolidPing",
				"Alice Admin hat Sie eingeladen, Acme Corp bei SolidPing als Admin beizutreten.",
			},
			i18n.LangSpanish: {
				"Te han invitado a unirte a Acme Corp en SolidPing",
				"Alice Admin te ha invitado a unirte a Acme Corp en SolidPing como administrador.",
			},
			i18n.LangItalian: {
				"Sei stato invitato a unirti a Acme Corp su SolidPing",                     //nolint:misspell // Italian copy
				"Alice Admin ti ha invitato a unirti a Acme Corp su SolidPing come admin.", //nolint:misspell // Italian copy
			},
			i18n.LangChinese: {"邀请你加入 SolidPing 上的 Acme Corp", "邀请你以管理员身份加入 SolidPing 上的 Acme Corp。"},
			i18n.LangPortugueseBR: {
				"Você foi convidado a entrar em Acme Corp no SolidPing",
				"Alice Admin convidou você para entrar em Acme Corp no SolidPing como administrador.",
			},
			i18n.LangPortuguesePT: {
				"Foi convidado a entrar em Acme Corp no SolidPing",
				"Alice Admin convidou-o a entrar em Acme Corp no SolidPing como administrador.",
			},
			i18n.LangRussian: {
				"Вас приглашают присоединиться к Acme Corp на SolidPing",
				"приглашает вас присоединиться к Acme Corp на SolidPing в роли администратора.",
			},
			i18n.LangPolish: {
				"Zaproszenie do dołączenia do Acme Corp w SolidPing",
				"Alice Admin zaprosił Cię do dołączenia do Acme Corp w SolidPing jako administrator.",
			},
			i18n.LangJapanese: {
				"SolidPing の Acme Corp に招待されました",
				"SolidPing の Acme Corp に管理者として参加するよう",
			},
			i18n.LangKorean: {
				"SolidPing의 Acme Corp 초대",
				"Alice Admin님이 SolidPing의 Acme Corp에 관리자로 합류하도록 초대했습니다.",
			},
		},
		"membership-request-new.html": {
			i18n.LangUkrainian: {
				"Нова заявка на вступ від Bob Builder до Acme Corp",
				"Bob Builder (bob@example.com) попросив приєднатися до Acme Corp на SolidPing.",
			},
			i18n.LangEnglish: {
				"New membership request from Bob Builder on Acme Corp",
				"\"I'd like to help monitor our new services.\"",
			},
			i18n.LangFrench: {
				"Nouvelle demande d'adhésion à Acme Corp : Bob Builder",
				"« I'd like to help monitor our new services. »",
			},
			i18n.LangGerman: {
				"Neue Mitgliedschaftsanfrage von Bob Builder für Acme Corp",
				"„I'd like to help monitor our new services.“",
			},
			i18n.LangSpanish: {
				"Nueva solicitud de adhesión de Bob Builder a Acme Corp",
				"«I'd like to help monitor our new services.»",
			},
			i18n.LangItalian: {
				"Nuova richiesta di adesione da Bob Builder su Acme Corp",
				"\"I'd like to help monitor our new services.\"",
			},
			i18n.LangChinese: {"Bob Builder 申请加入 Acme Corp", "“I'd like to help monitor our new services.”"},
			i18n.LangPortugueseBR: {
				"Nova solicitação de adesão de Bob Builder em Acme Corp",
				"\"I'd like to help monitor our new services.\"",
			},
			i18n.LangPortuguesePT: {
				"Novo pedido de adesão de Bob Builder a Acme Corp",
				"«I'd like to help monitor our new services.»",
			},
			i18n.LangRussian: {
				"Новая заявка на вступление от Bob Builder в Acme Corp",
				"просит присоединиться к Acme Corp на SolidPing.",
			},
			i18n.LangPolish: {
				"Nowa prośba o członkostwo od Bob Builder w Acme Corp",
				"Bob Builder (bob@example.com) poprosił o dołączenie do Acme Corp w SolidPing.",
			},
			i18n.LangJapanese: {
				"Acme Corp で Bob Builder からの新しい参加リクエスト",
				"「I'd like to help monitor our new services.」",
			},
			i18n.LangKorean: {
				"Acme Corp에서 Bob Builder님의 새 가입 요청",
				"\"I'd like to help monitor our new services.\"",
			},
		},
		"membership-request-decision.html": {
			i18n.LangUkrainian: {
				"Вашу заявку на вступ до Acme Corp схвалено",
				"Вашу заявку на вступ до Acme Corp на SolidPing схвалено. Тепер ви учасник із роллю спостерігач.",
			},
			i18n.LangEnglish: {"Your request to join Acme Corp was approved", "You're now a member with role viewer."},
			i18n.LangFrench: {
				"Votre demande d'adhésion à Acme Corp a été approuvée",
				"Vous êtes désormais membre avec le rôle lecteur.",
			},
			i18n.LangGerman: {
				"Ihre Anfrage zum Beitritt zu Acme Corp wurde genehmigt",
				"Sie sind jetzt Mitglied mit der Rolle Betrachter.",
			},
			i18n.LangSpanish: {
				"Se ha aprobado tu solicitud para unirte a Acme Corp",
				"Ahora eres miembro con el rol lector.",
			},
			i18n.LangItalian: {
				"La tua richiesta di aderire a Acme Corp è stata approvata",
				"Ora sei membro con ruolo osservatore.",
			},
			i18n.LangChinese: {
				"你加入 Acme Corp 的申请已获批准",
				"角色为查看者。",
			},
			i18n.LangPortugueseBR: {
				"Sua solicitação para entrar em Acme Corp foi aprovada",
				"Agora você é membro com o papel leitor.",
			},
			i18n.LangPortuguesePT: {
				"O seu pedido para entrar em Acme Corp foi aprovado",
				"É agora membro com o papel de leitor.",
			},
			i18n.LangRussian: {
				"Ваша заявка на вступление в Acme Corp одобрена",
				"Теперь вы участник с ролью наблюдателя.",
			},
			i18n.LangPolish: {
				"Twoja prośba o dołączenie do Acme Corp została zatwierdzona",
				"Jesteś teraz członkiem z rolą obserwator.",
			},
			i18n.LangJapanese: {
				"Acme Corp への参加リクエストが承認されました",
				"現在の役割は閲覧者です。",
			},
			i18n.LangKorean: {
				"Acme Corp 가입 요청이 승인되었습니다",
				"이제 뷰어 역할의 멤버입니다.",
			},
		},
	}

	require.Len(t, cases, len(accountTemplates), "every account template has expectations")

	for _, tmpl := range accountTemplates {
		for _, lang := range i18n.Supported() {
			t.Run(tmpl+"/"+lang, func(t *testing.T) {
				t.Parallel()
				r := require.New(t)

				loc := i18n.New(lang, "")
				subject, html, text := renderAccount(t, tmpl, loc, accountFixture(t, tmpl, loc))

				r.Equal(cases[tmpl][lang].subject, subject)
				r.Contains(text, cases[tmpl][lang].text)
				r.Contains(html, `<html lang="`+lang+`">`)
				r.NotContains(html+text, "—", "no em dash in the copy")
				requireNoMissingAccountKeys(t)
			})
		}
	}
}

// TestAccountMail_DatesInTheReaderZone: the security notices show the change
// in the reader's timezone, with its abbreviation.
func TestAccountMail_DatesInTheReaderZone(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	data := map[string]any{"ChangedAt": fixtureChangedAt(), "OldEmail": "alice@acme.com", "NewEmail": "alice@acme.org"}

	_, html, text := renderAccount(t, "password-changed.html", i18n.New(i18n.LangFrench, "Europe/Paris"), data)
	r.Contains(text, "modifié le 5 juil., 12:00 CEST.")
	r.Contains(html, "Modification effectuée le 5 juil., 12:00 CEST.")

	_, _, text = renderAccount(t, "email-changed.html", i18n.New(i18n.LangSpanish, "America/Mexico_City"), data)
	r.Contains(text, "el 5 jul, 04:00 CST.")
}

// TestAccountMail_EveryRoleAndDecision: the role and the decision pick whole
// translated sentences, so every role must have them in every language.
func TestAccountMail_EveryRoleAndDecision(t *testing.T) {
	t.Parallel()

	// invited is how the invitation names the role, approved how the approval
	// does.
	type roleWords struct{ invited, approved string }

	roles := map[string]map[string]roleWords{
		"admin": {
			i18n.LangUkrainian:    {"як адміністратор", "із роллю адміністратор."},
			i18n.LangEnglish:      {"as admin", "with role admin."},
			i18n.LangFrench:       {"qu'administrateur", "avec le rôle administrateur."},
			i18n.LangGerman:       {"als Admin", "mit der Rolle Admin."},
			i18n.LangSpanish:      {"como administrador", "con el rol administrador."},
			i18n.LangItalian:      {"come admin", "con ruolo admin."},
			i18n.LangChinese:      {"以管理员身份", "角色为管理员"},
			i18n.LangPortugueseBR: {"como administrador", "com o papel administrador."},
			i18n.LangPortuguesePT: {"como administrador", "com o papel de administrador."},
			i18n.LangRussian:      {"в роли администратора", "с ролью администратора."},
			i18n.LangPolish:       {"jako administrator", "z rolą administrator."},
			i18n.LangJapanese:     {"に管理者として参加するよう", "現在の役割は管理者です。"},
			i18n.LangKorean:       {"관리자로", "관리자 역할의 멤버입니다."},
		},
		"user": {
			i18n.LangUkrainian:    {"як користувач", "із роллю користувач."},
			i18n.LangEnglish:      {"as user", "with role user."},
			i18n.LangFrench:       {"qu'utilisateur", "avec le rôle utilisateur."},
			i18n.LangGerman:       {"als Benutzer", "mit der Rolle Benutzer."},
			i18n.LangSpanish:      {"como usuario", "con el rol usuario."},
			i18n.LangItalian:      {"come user", "con ruolo user."},
			i18n.LangChinese:      {"以用户身份", "角色为用户"},
			i18n.LangPortugueseBR: {"como usuário", "com o papel usuário."},
			i18n.LangPortuguesePT: {"como utilizador", "com o papel de utilizador."},
			i18n.LangRussian:      {"в роли пользователя", "с ролью пользователя."},
			i18n.LangPolish:       {"jako użytkownik", "z rolą użytkownik."},
			i18n.LangJapanese:     {"にユーザーとして参加するよう", "現在の役割はユーザーです。"},
			i18n.LangKorean:       {"사용자로", "사용자 역할의 멤버입니다."},
		},
		"viewer": {
			i18n.LangUkrainian:    {"як спостерігач", "із роллю спостерігач."},
			i18n.LangEnglish:      {"as viewer", "with role viewer."},
			i18n.LangFrench:       {"que lecteur", "avec le rôle lecteur."},
			i18n.LangGerman:       {"als Betrachter", "mit der Rolle Betrachter."},
			i18n.LangSpanish:      {"como lector", "con el rol lector."},
			i18n.LangItalian:      {"come osservatore", "con ruolo osservatore."},
			i18n.LangChinese:      {"以查看者身份", "角色为查看者"},
			i18n.LangPortugueseBR: {"como leitor", "com o papel leitor."},
			i18n.LangPortuguesePT: {"como leitor", "com o papel de leitor."},
			i18n.LangRussian:      {"в роли наблюдателя", "с ролью наблюдателя."},
			i18n.LangPolish:       {"jako obserwator", "z rolą obserwator."},
			i18n.LangJapanese:     {"に閲覧者として参加するよう", "現在の役割は閲覧者です。"},
			i18n.LangKorean:       {"뷰어로", "뷰어 역할의 멤버입니다."},
		},
	}

	rejectedSubjects := map[string]string{
		i18n.LangEnglish:      "Your request to join " + fixtureOrgName + " was rejected",
		i18n.LangFrench:       "Votre demande d'adhésion à " + fixtureOrgName + " a été rejetée",
		i18n.LangGerman:       "Ihre Anfrage zum Beitritt zu " + fixtureOrgName + " wurde abgelehnt",
		i18n.LangSpanish:      "Se ha rechazado tu solicitud para unirte a " + fixtureOrgName,
		i18n.LangItalian:      "La tua richiesta di aderire a " + fixtureOrgName + " è stata rifiutata",
		i18n.LangChinese:      "你加入 " + fixtureOrgName + " 的申请被拒绝",
		i18n.LangPortugueseBR: "Sua solicitação para entrar em " + fixtureOrgName + " foi rejeitada",
		i18n.LangPortuguesePT: "O seu pedido para entrar em " + fixtureOrgName + " foi rejeitado",
		i18n.LangKorean:       fixtureOrgName + " 가입 요청이 거부되었습니다",
		i18n.LangRussian:      "Ваша заявка на вступление в " + fixtureOrgName + " отклонена",
		i18n.LangPolish:       "Twoja prośba o dołączenie do " + fixtureOrgName + " została odrzucona",
		i18n.LangJapanese:     fixtureOrgName + " への参加リクエストは拒否されました",
		i18n.LangUkrainian:    "Вашу заявку на вступ до " + fixtureOrgName + " відхилено",
	}

	for role, words := range roles {
		for _, lang := range i18n.Supported() {
			t.Run(role+"/"+lang, func(t *testing.T) {
				t.Parallel()
				r := require.New(t)

				loc := i18n.New(lang, "")

				invite := accountFixture(t, "invitation.html", loc)
				invite["Role"] = role
				_, _, withInviter := renderAccount(t, "invitation.html", loc, invite)
				r.Contains(withInviter, fixturePersonName)
				r.Contains(withInviter, words[lang].invited)

				invite["InviterName"] = ""
				_, _, anonymous := renderAccount(t, "invitation.html", loc, invite)
				r.NotContains(anonymous, fixturePersonName)
				r.Contains(anonymous, words[lang].invited)

				decision := accountFixture(t, "membership-request-decision.html", loc)
				decision["Role"] = role
				approvedSubject, _, approvedText := renderAccount(t, "membership-request-decision.html", loc, decision)
				r.Contains(approvedText, words[lang].approved)

				decision["Decision"] = "rejected"
				decision["Reason"] = "Not this quarter"
				rejectedSubject, _, rejectedText := renderAccount(t, "membership-request-decision.html", loc, decision)
				r.Equal(rejectedSubjects[lang], rejectedSubject)
				r.NotEqual(approvedSubject, rejectedSubject)
				r.Contains(rejectedText, "Not this quarter")
				r.NotContains(rejectedText, words[lang].approved, "a rejection names no role")

				requireNoMissingAccountKeys(t)
			})
		}
	}
}

// TestAccountMail_JSONRoundTrip renders each fixture as the email job does,
// after its JSON round trip (times become RFC 3339 strings), and expects the
// same mail as a direct render.
func TestAccountMail_JSONRoundTrip(t *testing.T) {
	t.Parallel()

	for _, tmpl := range accountTemplates {
		for _, lang := range i18n.Supported() {
			t.Run(tmpl+"/"+lang, func(t *testing.T) {
				t.Parallel()
				r := require.New(t)

				loc := i18n.New(lang, "Europe/Paris")
				data := accountFixture(t, tmpl, loc)

				raw, err := json.Marshal(data)
				r.NoError(err)

				var decoded any
				r.NoError(json.Unmarshal(raw, &decoded))

				subject, html, text := renderAccount(t, tmpl, loc, data)
				jobSubject, jobHTML, jobText := renderAccount(t, tmpl, loc, decoded)

				r.Equal(subject, jobSubject)
				r.Equal(html, jobHTML)
				r.Equal(text, jobText)
			})
		}
	}
}
