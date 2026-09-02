package auth

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"strings"
	"time"
	"unicode"

	"hamyon/internal/domain"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type Claims struct {
	FamilyID string      `json:"fid"`
	Role     domain.Role `json:"role"`

	// TokenVersion — поколение, в котором выписан токен. Смена пароля
	// увеличивает счётчик у человека, и токены прежних поколений перестают
	// приниматься. Токены, выписанные до появления счётчика, поля не имеют, и
	// нулевое значение по умолчанию — это ровно то поколение, в котором они и
	// были выписаны.
	TokenVersion int `json:"tv"`

	jwt.RegisteredClaims
}

type Identity struct {
	UserID   string
	FamilyID string
	Role     domain.Role

	// TokenVersion — поколение, в котором выписан этот токен. Сверяется с тем,
	// что записано у человека: разошлись — значит пароль с тех пор меняли, и
	// доступ по этому токену оборван.
	TokenVersion int
}

func (i Identity) IsOwner() bool { return i.Role == domain.RoleOwner }

func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("auth hash password: %w", err)
	}
	return string(hash), nil
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func IssueToken(secret []byte, user domain.User, ttl time.Duration) (string, time.Time, error) {
	expiresAt := time.Now().Add(ttl)
	claims := Claims{
		FamilyID:     user.FamilyID,
		Role:         user.Role,
		TokenVersion: user.TokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID,
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("auth issue token: %w", err)
	}
	return signed, expiresAt, nil
}

func ParseToken(secret []byte, token string) (Identity, error) {
	claims := &Claims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil || !parsed.Valid {
		return Identity{}, domain.ErrForbidden
	}

	return Identity{
		UserID:       claims.Subject,
		FamilyID:     claims.FamilyID,
		Role:         claims.Role,
		TokenVersion: claims.TokenVersion,
	}, nil
}

// GenerateJoinCode делает короткий код, который владелец диктует родным, чтобы
// они присоединились к семье. Алфавит base32 без похожих друг на друга символов.
func GenerateJoinCode() (string, error) {
	raw := make([]byte, 5)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("auth generate join code: %w", err)
	}
	encoder := base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)
	return encoder.EncodeToString(raw), nil
}

// GenerateDeviceSecret делает случайную строку для входа устройства работника.
//
// Работник, пришедший по коду дела, ничего себе не придумывает: ни логина, ни
// пароля. Но токен живёт месяц, а работать человеку дольше — поэтому при входе
// сервер заводит ему пару и отдаёт её приложению, а оно молча перевходит, когда
// срок истёк. Человек этой пары не видит и не вводит: для него вход был один
// раз и навсегда.
//
// Логин обязан быть уникальным на весь сервер, поэтому берётся случайным, а не
// собирается из имени дела: два кафе у разных хозяев назывались бы одинаково.
func GenerateDeviceSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("auth generate device secret: %w", err)
	}
	encoder := base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)
	return encoder.EncodeToString(raw), nil
}

// recoveryGroup — длина части, на которые разбит код восстановления. Ею
// пользуются и выдача, и разбор введённого, чтобы форма кода задавалась в одном
// месте: разойдись они, человек записал бы код в одном виде, а сверялся бы с
// другим.
const recoveryGroup = 6

// GenerateRecoveryCode делает код, которым главный вернёт себе доступ, если
// забудет пароль. Длиннее кода приглашения: тот диктуют своим и меняют, а этот
// человек хранит годами, и подобрать его не должно быть возможно.
func GenerateRecoveryCode() (string, error) {
	raw := make([]byte, 15)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("auth generate recovery code: %w", err)
	}
	encoder := base32.NewEncoding("ABCDEFGHJKLMNPQRSTUVWXYZ23456789").WithPadding(base32.NoPadding)
	// Разбиваем на части тем же кодом, что разбирает введённое: так выданное и
	// принимаемое совпадают по построению.
	return NormalizeRecoveryCode(encoder.EncodeToString(raw)), nil
}

// NormalizeRecoveryCode приводит введённое к виду, в котором код выдавался.
// Человек списывает код с бумажки спустя месяцы: строчными, без дефисов, с
// пробелами вместо них. Хеш в базе посчитан от кода с дефисами, поэтому мало
// выбросить разделители — их надо расставить обратно ровно так, как при выдаче.
//
// Всё, что не буква и не цифра, считается разделителем и выбрасывается, а
// оставшееся снова режется на группы по recoveryGroup. Значащие символы при
// этом не теряются: в алфавите кода только заглавные буквы и цифры.
func NormalizeRecoveryCode(code string) string {
	plain := significantOnly(code)
	var grouped strings.Builder
	for start := 0; start < len(plain); start += recoveryGroup {
		if start > 0 {
			grouped.WriteByte('-')
		}
		end := min(start+recoveryGroup, len(plain))
		grouped.WriteString(plain[start:end])
	}
	return grouped.String()
}

// NormalizeJoinCode приводит введённый код приглашения к тому виду, в котором
// он выдан. Код диктуют вслух и переписывают с чужого экрана, поэтому в нём
// оказываются пробелы, дефисы и строчные буквы — обрезать одни лишь края
// строки мало: код с пробелом посередине не находился, и человек получал
// «семья не найдена» при верном коде.
//
// Значащие символы не теряются: в алфавите кода только заглавные буквы и цифры,
// и притом без похожих друг на друга — ни нуля с буквой O, ни единицы с I.
func NormalizeJoinCode(code string) string {
	return significantOnly(code)
}

// significantOnly оставляет только буквы и цифры, приводя их к заглавным. Всё
// остальное — разделители, как бы человек их ни записал.
func significantOnly(code string) string {
	var letters strings.Builder
	for _, symbol := range strings.ToUpper(strings.TrimSpace(code)) {
		if unicode.IsLetter(symbol) || unicode.IsDigit(symbol) {
			letters.WriteRune(symbol)
		}
	}
	return letters.String()
}

// phoneCountryCode — код Таджикистана, и он не спрашивается: человек вводит
// только свои девять цифр. Номер хранится и сравнивается в одном виде —
// 992XXXXXXXXX, без плюса, пробелов и дефисов.
//
// Приводить обязательно: логин на сервере уникален, и записав номер при
// регистрации как «+992 90 123 45 67», а при входе как «901234567», человек
// оказался бы двумя разными людьми — вторым, которого не существует.
const phoneCountryCode = "992"
const phoneLocalDigits = 9

// NormalizePhone приводит номер к виду 992XXXXXXXXX. Пустая строка означает,
// что это не номер: тогда логин — почта из Google или ключ устройства, и
// трогать его нельзя.
func NormalizePhone(raw string) string {
	digits := make([]rune, 0, len(raw))
	for _, symbol := range strings.TrimSpace(raw) {
		switch {
		case symbol >= '0' && symbol <= '9':
			digits = append(digits, symbol)
		case symbol == '+' || symbol == ' ' || symbol == '-' ||
			symbol == '(' || symbol == ')':
			// Разделители, которыми номер пишут на бумаге и в переписке.
		default:
			// Буква или что угодно ещё — это не номер.
			return ""
		}
	}

	switch {
	case len(digits) == phoneLocalDigits:
		return phoneCountryCode + string(digits)
	case len(digits) == len(phoneCountryCode)+phoneLocalDigits &&
		strings.HasPrefix(string(digits), phoneCountryCode):
		return string(digits)
	}
	return ""
}

// IsPhoneLogin говорит, что логин — это номер в нашем виде.
func IsPhoneLogin(login string) bool { return NormalizePhone(login) == login && login != "" }

// NormalizeLogin приводит логин к тому виду, в котором он лежит на сервере.
// Номер — к цифрам, всё остальное — к строчным: почту диктуют и пишут
// вперемешку регистрами, а искать надо одно и то же.
func NormalizeLogin(login string) string {
	if phone := NormalizePhone(login); phone != "" {
		return phone
	}
	return strings.ToLower(strings.TrimSpace(login))
}

type identityKey struct{}

func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, identity)
}

func IdentityFrom(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityKey{}).(Identity)
	return identity, ok
}
