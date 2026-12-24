// Package incidentpublications implements the incident publication overlay:
// the object that says "this incident is visible on this status page, under
// this customer-readable title, in this state" (spec 2026-08-19-08).
//
// Everything this package writes is customer-facing. The single hard rule it
// exists to enforce is that NOTHING derived from a probe — a check's error
// string, a response body, `results.output`, an incident's `details` blob —
// may reach any field it produces. Those routinely carry internal hostnames,
// IPs and stack fragments. The templates below are the only source of public
// narrative text, and they interpolate exactly one value: the resource's
// PUBLIC display name, which the page already renders.
//
//nolint:gosmopolitan // a per-language table: zh is Chinese, ru Russian and pl Polish
package incidentpublications

import (
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/i18n"
)

// templateKey names one public narrative template. The value is also the
// message key suffix dash0 and status0 render it from ("publication." + key),
// so a visitor reading the page in another language than the page's own gets
// the same sentence in theirs. Never rename one: it is stored in
// incident_publications.public_title_i18n and status_updates.*_i18n.
type templateKey string

// The `%s` slot of every template is the resource's public display name —
// never a check slug, never an incident title, never probe output.
const (
	// keyOpenedTitle is the publication's public title, e.g. "Payments API is
	// experiencing issues".
	keyOpenedTitle templateKey = "openedTitle"
	// keyOpenedBody is the first `investigating` update.
	keyOpenedBody templateKey = "openedBody"
	// keyGroupOpenedTitle is used when the affected component could not be
	// named (a group resource with no public name, or a multi-resource
	// incident). It also stands in for the name in the other templates then.
	keyGroupOpenedTitle templateKey = "groupOpenedTitle"
	// keyResolvedTitle / keyResolvedBody close an untouched auto-publication.
	keyResolvedTitle templateKey = "resolvedTitle"
	keyResolvedBody  templateKey = "resolvedBody"
	// keyResolvedGenericBody closes a publication a person resolved without
	// writing a message, when "X is operating normally again" cannot be said:
	// no component to name, or its check is not up.
	keyResolvedGenericBody templateKey = "resolvedGenericBody"
	// keyMonitoringTitle / keyMonitoringBody are posted instead of a resolve
	// when a human has taken the narrative over (`if_untouched` policy): the
	// automation reports the recovery and leaves the final word to them.
	keyMonitoringTitle templateKey = "monitoringTitle"
	keyMonitoringBody  templateKey = "monitoringBody"
	// keyRelapseTitle / keyRelapseBody reopen a publication after a relapse.
	keyRelapseTitle templateKey = "relapseTitle"
	keyRelapseBody  templateKey = "relapseBody"
	// keyAlsoAffectingTitle / keyAlsoAffectingBody announce a new member
	// joining a group incident.
	keyAlsoAffectingTitle templateKey = "alsoAffectingTitle"
	keyAlsoAffectingBody  templateKey = "alsoAffectingBody"
	// keyRemovedTitle / keyRemovedBody close a publication whose check was
	// deleted: there is nothing left to recover, so the entry is resolved
	// whatever the page's auto_resolve policy says. keyRemovedGenericTitle
	// replaces keyRemovedTitle when the resource can no longer be named (its
	// page row usually leaves with the check).
	keyRemovedTitle        templateKey = "removedTitle"
	keyRemovedGenericTitle templateKey = "removedGenericTitle"
	keyRemovedBody         templateKey = "removedBody"
)

// I18nKeyPrefix prefixes every templateKey in the stored recipes and in the
// frontends' locale files.
const I18nKeyPrefix = "publication."

// templateSet is one language's worth of public narrative strings.
type templateSet map[templateKey]string

// renderedText is one templated sentence: the literal text in the page
// language (what mails, feeds and webhooks carry) and the recipe a client
// renders in its reader's language.
type renderedText struct {
	Value string
	I18n  *models.LocalizedText
}

// render fills template key with name. An empty name means the component
// could not be named: the group title stands in for it, and the recipe
// carries no name so the client substitutes its own translation of that
// title.
func (t templateSet) render(key templateKey, name string) renderedText {
	format := t[key]

	var params *models.LocalizedParams

	if strings.Contains(format, "%s") {
		if name == "" {
			name = t[keyGroupOpenedTitle]
		} else {
			params = &models.LocalizedParams{Name: name}
		}

		format = fmt.Sprintf(format, name)
	}

	return renderedText{Value: format, I18n: models.NewLocalizedText(I18nKeyPrefix+string(key), params)}
}

// The Spanish and Portuguese entries below trip the English-only spell
// checker on words like "problemas"; the table is translated copy, not prose.
//
//nolint:gochecknoglobals,misspell // static translation table, treated as a constant.
var publicTemplates = map[string]templateSet{
	"en": {
		keyOpenedTitle:         "%s is experiencing issues",
		keyOpenedBody:          "We are investigating an issue affecting %s.",
		keyGroupOpenedTitle:    "Some services are experiencing issues",
		keyResolvedTitle:       "%s has recovered",
		keyResolvedBody:        "%s is operating normally again. This incident is resolved.",
		keyResolvedGenericBody: "This incident is resolved.",
		keyMonitoringTitle:     "%s has recovered",
		keyMonitoringBody:      "The affected component has recovered. We are monitoring the situation.",
		keyRelapseTitle:        "%s is experiencing issues again",
		keyRelapseBody:         "%s is affected again. We are investigating.",
		keyAlsoAffectingTitle:  "This incident is also affecting %s",
		keyAlsoAffectingBody:   "%s is now affected by this incident as well.",
		keyRemovedTitle:        "%s is no longer monitored",
		keyRemovedGenericTitle: "The affected service is no longer monitored",
		keyRemovedBody:         "The monitored resource was removed. This incident is resolved.",
	},
	"fr": {
		keyOpenedTitle:         "%s rencontre des difficultés",
		keyOpenedBody:          "Nous investiguons un incident affectant %s.",
		keyGroupOpenedTitle:    "Certains services rencontrent des difficultés",
		keyResolvedTitle:       "%s a été rétabli",
		keyResolvedBody:        "%s fonctionne de nouveau normalement. L'incident est résolu.",
		keyResolvedGenericBody: "L'incident est résolu.",
		keyMonitoringTitle:     "%s a été rétabli",
		keyMonitoringBody:      "Le composant affecté a été rétabli. Nous surveillons la situation.",
		keyRelapseTitle:        "%s rencontre de nouveau des difficultés",
		keyRelapseBody:         "%s est de nouveau affecté. Nous investiguons.",
		keyAlsoAffectingTitle:  "Cet incident affecte également %s",
		keyAlsoAffectingBody:   "%s est désormais également affecté par cet incident.",
		keyRemovedTitle:        "%s n'est plus surveillé",
		keyRemovedGenericTitle: "Le service affecté n'est plus surveillé",
		keyRemovedBody:         "La ressource surveillée a été retirée. L'incident est résolu.",
	},
	"de": {
		keyOpenedTitle:         "%s hat Probleme",
		keyOpenedBody:          "Wir untersuchen eine Störung, die %s betrifft.",
		keyGroupOpenedTitle:    "Einige Dienste haben Probleme",
		keyResolvedTitle:       "%s ist wiederhergestellt",
		keyResolvedBody:        "%s funktioniert wieder normal. Die Störung ist behoben.",
		keyResolvedGenericBody: "Die Störung ist behoben.",
		keyMonitoringTitle:     "%s ist wiederhergestellt",
		keyMonitoringBody:      "Die betroffene Komponente ist wiederhergestellt. Wir beobachten die Lage.",
		keyRelapseTitle:        "%s hat erneut Probleme",
		keyRelapseBody:         "%s ist erneut betroffen. Wir untersuchen das Problem.",
		keyAlsoAffectingTitle:  "Diese Störung betrifft auch %s",
		keyAlsoAffectingBody:   "%s ist nun ebenfalls von dieser Störung betroffen.",
		keyRemovedTitle:        "%s wird nicht mehr überwacht",
		keyRemovedGenericTitle: "Der betroffene Dienst wird nicht mehr überwacht",
		keyRemovedBody:         "Die überwachte Ressource wurde entfernt. Die Störung ist behoben.",
	},
	"es": {
		keyOpenedTitle:         "%s está experimentando problemas",
		keyOpenedBody:          "Estamos investigando una incidencia que afecta a %s.",
		keyGroupOpenedTitle:    "Algunos servicios están experimentando problemas",
		keyResolvedTitle:       "%s se ha recuperado",
		keyResolvedBody:        "%s vuelve a funcionar con normalidad. La incidencia está resuelta.",
		keyResolvedGenericBody: "La incidencia está resuelta.",
		keyMonitoringTitle:     "%s se ha recuperado",
		keyMonitoringBody:      "El componente afectado se ha recuperado. Estamos supervisando la situación.",
		keyRelapseTitle:        "%s vuelve a experimentar problemas",
		keyRelapseBody:         "%s está afectado de nuevo. Estamos investigando.",
		keyAlsoAffectingTitle:  "Esta incidencia también afecta a %s",
		keyAlsoAffectingBody:   "%s también está afectado por esta incidencia.",
		keyRemovedTitle:        "%s ya no se supervisa",
		keyRemovedGenericTitle: "El servicio afectado ya no se supervisa",
		keyRemovedBody:         "El recurso supervisado se ha eliminado. La incidencia está resuelta.",
	},
	"it": {
		keyOpenedTitle:         "%s sta riscontrando problemi",
		keyOpenedBody:          "Stiamo indagando su un problema che riguarda %s.",
		keyGroupOpenedTitle:    "Alcuni servizi riscontrano problemi",
		keyResolvedTitle:       "%s funziona di nuovo",
		keyResolvedBody:        "%s funziona di nuovo regolarmente. L'incidente è stato risolto.",
		keyResolvedGenericBody: "L'incidente è stato risolto.",
		keyMonitoringTitle:     "%s funziona di nuovo",
		keyMonitoringBody:      "Il componente interessato è stato ripristinato. Stiamo monitorando la situazione.",
		keyRelapseTitle:        "%s presenta di nuovo problemi",
		keyRelapseBody:         "%s è di nuovo interessato. Stiamo indagando.",
		keyAlsoAffectingTitle:  "Questo incidente riguarda anche %s",
		keyAlsoAffectingBody:   "%s è ora interessato anche da questo incidente.",
		keyRemovedTitle:        "%s non è più monitorato",
		keyRemovedGenericTitle: "Il servizio interessato non è più monitorato",
		keyRemovedBody:         "La risorsa monitorata è stata rimossa. L'incidente è stato risolto.",
	},
	"pt-BR": {
		keyOpenedTitle:         "%s está passando por problemas",
		keyOpenedBody:          "Estamos investigando um problema que afeta %s.",
		keyGroupOpenedTitle:    "Alguns serviços estão passando por problemas",
		keyResolvedTitle:       "%s se recuperou",
		keyResolvedBody:        "%s voltou a funcionar normalmente. Este incidente está resolvido.",
		keyResolvedGenericBody: "Este incidente está resolvido.",
		keyMonitoringTitle:     "%s se recuperou",
		keyMonitoringBody:      "O componente afetado se recuperou. Estamos monitorando a situação.",
		keyRelapseTitle:        "%s está passando por problemas novamente",
		keyRelapseBody:         "%s voltou a ser afetado. Estamos investigando.",
		keyAlsoAffectingTitle:  "Este incidente também está afetando %s",
		keyAlsoAffectingBody:   "%s agora também é afetado por este incidente.",
		keyRemovedTitle:        "%s não é mais monitorado",
		keyRemovedGenericTitle: "O serviço afetado não é mais monitorado",
		keyRemovedBody:         "O recurso monitorado foi removido. Este incidente está resolvido.",
	},
	"pt-PT": {
		keyOpenedTitle:         "%s está a passar por problemas",
		keyOpenedBody:          "Estamos a investigar um problema que afeta %s.",
		keyGroupOpenedTitle:    "Alguns serviços estão a passar por problemas",
		keyResolvedTitle:       "%s recuperou",
		keyResolvedBody:        "%s voltou a funcionar normalmente. Este incidente está resolvido.",
		keyResolvedGenericBody: "Este incidente está resolvido.",
		keyMonitoringTitle:     "%s recuperou",
		keyMonitoringBody:      "O componente afetado recuperou. Estamos a monitorizar a situação.",
		keyRelapseTitle:        "%s está de novo a passar por problemas",
		keyRelapseBody:         "%s voltou a ser afetado. Estamos a investigar.",
		keyAlsoAffectingTitle:  "Este incidente também está a afetar %s",
		keyAlsoAffectingBody:   "%s passa agora também a ser afetado por este incidente.",
		keyRemovedTitle:        "%s já não é monitorizado",
		keyRemovedGenericTitle: "O serviço afetado já não é monitorizado",
		keyRemovedBody:         "O recurso monitorizado foi removido. Este incidente está resolvido.",
	},
	"uk": {
		keyOpenedTitle:         "%s: виникли проблеми",
		keyOpenedBody:          "Ми розслідуємо проблему, яка впливає на %s.",
		keyGroupOpenedTitle:    "Деякі сервіси працюють з перебоями",
		keyResolvedTitle:       "%s: роботу відновлено",
		keyResolvedBody:        "%s знову працює у звичайному режимі. Інцидент вирішено.",
		keyResolvedGenericBody: "Інцидент вирішено.",
		keyMonitoringTitle:     "%s: роботу відновлено",
		keyMonitoringBody:      "Зачеплений компонент відновлено. Ми спостерігаємо за ситуацією.",
		keyRelapseTitle:        "%s: проблеми виникли знову",
		keyRelapseBody:         "Проблема знову впливає на %s. Ми розслідуємо.",
		keyAlsoAffectingTitle:  "Цей інцидент також впливає на %s",
		keyAlsoAffectingBody:   "Тепер цей інцидент впливає й на %s.",
		keyRemovedTitle:        "%s більше не відстежується",
		keyRemovedGenericTitle: "Зачеплений сервіс більше не відстежується",
		keyRemovedBody:         "Відстежуваний ресурс було видалено. Інцидент вирішено.",
	},
	"zh": {
		keyOpenedTitle:         "%s 出现故障",
		keyOpenedBody:          "我们正在调查影响 %s 的问题。",
		keyGroupOpenedTitle:    "部分服务出现故障",
		keyResolvedTitle:       "%s 已恢复",
		keyResolvedBody:        "%s 已恢复正常运行。本次故障已解决。",
		keyResolvedGenericBody: "本次故障已解决。",
		keyMonitoringTitle:     "%s 已恢复",
		keyMonitoringBody:      "受影响的组件已恢复。我们正在监控情况。",
		keyRelapseTitle:        "%s 再次出现故障",
		keyRelapseBody:         "%s 再次受到影响。我们正在调查。",
		keyAlsoAffectingTitle:  "本次故障也影响了 %s",
		keyAlsoAffectingBody:   "%s 现在也受到本次故障影响。",
		keyRemovedTitle:        "%s 已不再被监控",
		keyRemovedGenericTitle: "受影响的服务已不再被监控",
		keyRemovedBody:         "被监控的服务已被移除。本次故障已解决。",
	},
	"ja": {
		keyOpenedTitle:         "%s で障害が発生しています",
		keyOpenedBody:          "%s に影響する問題を調査しています。",
		keyGroupOpenedTitle:    "一部のサービスで障害が発生しています",
		keyResolvedTitle:       "%s は復旧しました",
		keyResolvedBody:        "%s は正常に動作しています。インシデントは解決済みです。",
		keyResolvedGenericBody: "インシデントは解決済みです。",
		keyMonitoringTitle:     "%s は復旧しました",
		keyMonitoringBody:      "影響を受けていたコンポーネントは復旧しました。状況を監視しています。",
		keyRelapseTitle:        "%s で再び障害が発生しています",
		keyRelapseBody:         "%s が再び影響を受けています。調査中です。",
		keyAlsoAffectingTitle:  "このインシデントは %s にも影響しています",
		keyAlsoAffectingBody:   "%s もこのインシデントの影響を受けています。",
		keyRemovedTitle:        "%s は監視対象外になりました",
		keyRemovedGenericTitle: "影響を受けていたサービスは監視対象外になりました",
		keyRemovedBody:         "監視対象のリソースが削除されました。インシデントは解決済みです。",
	},
	"ru": {
		keyOpenedTitle:         "%s: возникли проблемы",
		keyOpenedBody:          "Мы расследуем проблему, затрагивающую %s.",
		keyGroupOpenedTitle:    "Некоторые сервисы работают с перебоями",
		keyResolvedTitle:       "%s: работа восстановлена",
		keyResolvedBody:        "%s снова работает в обычном режиме. Инцидент устранён.",
		keyResolvedGenericBody: "Инцидент устранён.",
		keyMonitoringTitle:     "%s: работа восстановлена",
		keyMonitoringBody:      "Затронутый компонент восстановлен. Мы наблюдаем за ситуацией.",
		keyRelapseTitle:        "%s: проблемы возникли снова",
		keyRelapseBody:         "Проблема снова затрагивает %s. Мы расследуем.",
		keyAlsoAffectingTitle:  "Этот инцидент также затрагивает %s",
		keyAlsoAffectingBody:   "Этот инцидент теперь затрагивает и %s.",
		keyRemovedTitle:        "%s больше не отслеживается",
		keyRemovedGenericTitle: "Затронутый сервис больше не отслеживается",
		keyRemovedBody:         "Отслеживаемый ресурс был удалён. Инцидент устранён.",
	},
	"pl": {
		keyOpenedTitle:         "%s: wystąpiły problemy",
		keyOpenedBody:          "Badamy problem dotyczący %s.",
		keyGroupOpenedTitle:    "Niektóre usługi mają problemy",
		keyResolvedTitle:       "%s znów działa",
		keyResolvedBody:        "%s znów działa normalnie. Incydent został rozwiązany.",
		keyResolvedGenericBody: "Incydent został rozwiązany.",
		keyMonitoringTitle:     "%s znów działa",
		keyMonitoringBody:      "Dotknięty komponent został przywrócony. Monitorujemy sytuację.",
		keyRelapseTitle:        "%s: problemy powróciły",
		keyRelapseBody:         "%s znowu ma problemy. Badamy sprawę.",
		keyAlsoAffectingTitle:  "Ten incydent dotyczy również %s",
		keyAlsoAffectingBody:   "Ten incydent dotyczy teraz również %s.",
		keyRemovedTitle:        "%s: monitorowanie zakończone",
		keyRemovedGenericTitle: "Dotknięta usługa nie jest już monitorowana",
		keyRemovedBody:         "Monitorowany zasób został usunięty. Incydent został rozwiązany.",
	},
	"ko": {
		keyOpenedTitle:         "%s: 문제가 발생했습니다",
		keyOpenedBody:          "%s에 영향을 주는 문제를 조사하고 있습니다.",
		keyGroupOpenedTitle:    "일부 서비스에 문제가 발생했습니다",
		keyResolvedTitle:       "%s이(가) 복구되었습니다",
		keyResolvedBody:        "%s이(가) 정상 운영으로 복구되었습니다. 인시던트가 해결되었습니다.",
		keyResolvedGenericBody: "인시던트가 해결되었습니다.",
		keyMonitoringTitle:     "%s이(가) 복구되었습니다",
		keyMonitoringBody:      "영향을 받은 구성 요소가 복구되었습니다. 상황을 모니터링하고 있습니다.",
		keyRelapseTitle:        "%s: 문제가 재발했습니다",
		keyRelapseBody:         "%s이(가) 다시 영향을 받고 있습니다. 조사 중입니다.",
		keyAlsoAffectingTitle:  "이 인시던트는 %s에도 영향을 줍니다",
		keyAlsoAffectingBody:   "이제 이 인시던트는 %s에도 영향을 줍니다.",
		keyRemovedTitle:        "%s: 모니터링 종료",
		keyRemovedGenericTitle: "영향을 받은 서비스가 더 이상 모니터링되지 않습니다",
		keyRemovedBody:         "모니터링되던 리소스가 제거되었습니다. 인시던트가 해결되었습니다.",
	},
}

// defaultLanguage is the fallback for any page whose language is unset or not
// translated here. English, matching the subscriber-mail templates.
const defaultLanguage = i18n.LangEnglish

// templatesFor resolves a page language ("fr", "fr-FR", "" …) to a template
// set, falling back to English. Matching is on the primary subtag and is
// case-insensitive, so "FR-ca" resolves to French rather than silently
// dropping to English.
func templatesFor(language *string) templateSet {
	if language == nil {
		return publicTemplates[defaultLanguage]
	}

	if set, ok := publicTemplates[i18n.Normalize(*language)]; ok {
		return set
	}

	return publicTemplates[defaultLanguage]
}
