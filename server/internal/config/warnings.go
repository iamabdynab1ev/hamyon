package config

import "strings"

// Warnings перечисляет настройки, опасные для сервера, открытого наружу.
//
// Пока сервер стоит на своём компьютере, всё это безобидно: разрешить любой
// источник, работать без шифрования, не доверять заголовкам прокси. Ровно те же
// настройки на сервере с доменом означают дыры — а переносят обычно тот же
// .env, потому что «работало же».
//
// Поэтому не запрещаем, а говорим вслух при каждом запуске: судить о том, стоит
// ли сервер наружу, приложению не по чему, а человеку по чему.
//
// Признаком выхода наружу считаем PUBLIC_URL: у себя там localhost, снаружи —
// домен.
func (c Config) Warnings() []string {
	if !c.looksPublic() {
		return nil
	}

	var warnings []string

	if strings.HasPrefix(c.PublicURL, "http://") {
		warnings = append(warnings,
			"PUBLIC_URL без https: пароли и токены пойдут по сети открытым текстом")
	}

	for _, origin := range c.AllowedOrigins {
		if strings.TrimSpace(origin) == "*" {
			warnings = append(warnings,
				"CORS_ORIGINS=*: к серверу сможет обращаться любая страница в интернете")
			break
		}
	}

	if !c.TrustProxyHeaders {
		warnings = append(warnings,
			"TRUST_PROXY_HEADERS выключен: за обратным прокси все запросы выглядят "+
				"пришедшими с одного адреса, и ограничение частоты бьёт по своим")
	}

	return warnings
}

// looksPublic — похоже ли, что сервер виден снаружи. Без PUBLIC_URL судить не о
// чем: он не задан, пока сервер поднимают у себя.
func (c Config) looksPublic() bool {
	if c.PublicURL == "" {
		return false
	}
	for _, local := range []string{"localhost", "127.0.0.1", "0.0.0.0", "[::1]"} {
		if strings.Contains(c.PublicURL, local) {
			return false
		}
	}
	return true
}
