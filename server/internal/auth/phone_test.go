package auth

import "testing"

// Номер человек вводит как придётся: с плюсом, через пробелы, через дефисы, с
// кодом страны и без. Хранится он в одном виде — иначе один и тот же человек,
// записав номер при входе иначе, чем при регистрации, оказался бы вторым, и
// сервер сказал бы ему «неверный логин или пароль».
func TestPhoneComesToOneShape(t *testing.T) {
	same := []string{
		"501234567",
		"50 123 45 67",
		"50-123-45-67",
		"992501234567",
		"+992501234567",
		"+992 50 123 45 67",
		" +992 (50) 123-45-67 ",
	}
	for _, written := range same {
		if got := NormalizePhone(written); got != "992501234567" {
			t.Fatalf("номер %q привёлся к %q", written, got)
		}
		if got := NormalizeLogin(written); got != "992501234567" {
			t.Fatalf("логин %q привёлся к %q", written, got)
		}
	}
}

// Не номер — не трогаем. Почта приходит от Google, ключ устройства сервер
// выдаёт сам работнику: приведи мы их как номер, войти стало бы нечем.
func TestWhatIsNotAPhoneStaysAsItWas(t *testing.T) {
	notPhones := []string{
		"papa@example.com",
		"PAPA@Example.COM",
		"mh7m6pallepwdn9l7hmw7cd7gwrlxxdm",
		"",
		// Цифры, но не столько, сколько в номере.
		"12345",
		"9925012345678",
		// Код чужой страны в нашем виде не хранится.
		"79261234567",
	}
	for _, login := range notPhones {
		if got := NormalizePhone(login); got != "" {
			t.Fatalf("%q сочли номером: %q", login, got)
		}
	}

	if got := NormalizeLogin("PAPA@Example.COM"); got != "papa@example.com" {
		t.Fatalf("почта привелась к %q", got)
	}
	if got := NormalizeLogin("mh7M6PAL"); got != "mh7m6pal" {
		t.Fatalf("ключ устройства привёлся к %q", got)
	}
}

func TestIsPhoneLogin(t *testing.T) {
	if !IsPhoneLogin("992501234567") {
		t.Fatal("наш номер не признан номером")
	}
	for _, login := range []string{"501234567", "papa@example.com", ""} {
		if IsPhoneLogin(login) {
			t.Fatalf("%q сочли готовым номером", login)
		}
	}
}
