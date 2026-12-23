package i18n_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/i18n"
)

func TestFromAcceptLanguage(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.Equal("fr", i18n.FromAcceptLanguage("fr-FR,fr;q=0.9,en;q=0.8"))
	r.Equal("de", i18n.FromAcceptLanguage("sv, de;q=0.5"))
	// Portuguese keeps its region: a Brazilian browser must not get pt-PT.
	r.Equal("pt-BR", i18n.FromAcceptLanguage("pt-BR,pt;q=0.9,en;q=0.8"))
	r.Equal("pt-PT", i18n.FromAcceptLanguage("pt-PT,pt;q=0.9"))
	r.Equal("pt-PT", i18n.FromAcceptLanguage("pt"))
	r.Equal("pt-PT", i18n.FromAcceptLanguage("pt-AO,en;q=0.5"))
	r.Equal("pt-BR", i18n.FromAcceptLanguage("es;q=0.4, pt_BR;q=0.9"), "by weight, and _ is a separator")
	r.Equal("ru", i18n.FromAcceptLanguage("ru-RU,ru;q=0.9,en;q=0.8"))
	r.Equal("ru", i18n.FromAcceptLanguage("ru"))
	r.Equal("pl", i18n.FromAcceptLanguage("pl-PL,pl;q=0.9,en;q=0.8"))
	r.Equal("pl", i18n.FromAcceptLanguage("pl"))
	r.Equal("ja", i18n.FromAcceptLanguage("ja-JP,ja;q=0.9,en;q=0.8"))
	r.Equal("ja", i18n.FromAcceptLanguage("ja"))
	r.Equal("ko", i18n.FromAcceptLanguage("ko-KR,ko;q=0.9,en;q=0.8"))
	r.Equal("ko", i18n.FromAcceptLanguage("ko"))
	r.Empty(i18n.FromAcceptLanguage("sv"))
	r.Equal("it", i18n.FromAcceptLanguage("it-IT,it;q=0.9,en;q=0.8"))
	r.Equal("it", i18n.FromAcceptLanguage("it"))
	r.Equal("uk", i18n.FromAcceptLanguage("uk-UA,uk;q=0.9,en;q=0.8"))
	r.Equal("uk", i18n.FromAcceptLanguage("uk"))
	r.Empty(i18n.FromAcceptLanguage(""))
	r.Empty(i18n.FromAcceptLanguage(";;;=="))
}

func TestLocaleHas(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	loc := i18n.New("fr", "")
	r.True(loc.Has("feed.types.incident.created"))
	r.False(loc.Has("feed.types.incident.nope"))
}
