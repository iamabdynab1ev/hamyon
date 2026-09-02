package domain

import (
	"errors"
	"time"
)

type Role string

const (
	RoleOwner  Role = "owner"
	RoleMember Role = "member"
)

// Status — состояние участника. Зарегистрировавшийся по коду сначала ждёт, пока
// главный подтвердит: деньги даёт он, и кто попадёт в его отчёт, решает он.
type Status string

const (
	StatusPending  Status = "pending"
	StatusActive   Status = "active"
	StatusDisabled Status = "disabled"
)

type Family struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	JoinCode  string    `json:"joinCode"`
	CreatedAt time.Time `json:"createdAt"`
}

type User struct {
	ID        string    `json:"id"`
	FamilyID  string    `json:"familyId"`
	Login     string    `json:"login"`
	Name      string    `json:"name"`
	Role      Role      `json:"role"`
	Status    Status    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`

	// AccountID — счёт бизнеса, за которым закреплён работник. Пусто у
	// руководителя и у того, кого позвали общим кодом семьи: они видят все
	// дела, а не одно.
	AccountID string `json:"accountId,omitempty"`

	// TokenVersion — поколение токенов этого человека. Смена пароля его
	// увеличивает, и токены прежнего поколения перестают приниматься: пароль
	// меняют в том числе потому, что до устройства кто-то добрался, и старый
	// доступ должен оборваться. Приложению это знать незачем, наружу не отдаём.
	TokenVersion int `json:"-"`
}

// Account — счёт бизнеса. У каждого свой код приглашения: работник вводит его
// при регистрации и оказывается закреплён за этим счётом, а не за семьёй
// вообще. Сколько дел у руководителя — столько счетов и столько кодов.
//
// Подсчета, которые работник заводит внутри своего счёта, сюда не попадают:
// они живут в приложении и складываются в общий счёт там же. Здесь только
// главные счета — те, у которых есть код.
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	// MemberName — имя работника, которое руководитель вписал, открывая дело.
	// Человек по коду ничего о себе не сообщает: кто он, решено заранее.
	MemberName string `json:"memberName"`

	// JoinCode отдаётся только руководителю: это ключ от его бизнеса.
	JoinCode  string    `json:"joinCode,omitempty"`
	CreatedAt time.Time `json:"createdAt"`

	// CodeUsedAt — когда по коду вошли. Пока пусто, код действует; после
	// первого входа он погашен, и руководитель выдаёт новый, если нужно.
	CodeUsedAt *time.Time `json:"codeUsedAt,omitempty"`
}

// CodeIsSpent говорит, что по коду уже вошли и второй раз он не сработает.
func (a Account) CodeIsSpent() bool { return a.CodeUsedAt != nil }

// SyncFile описывает выложенный устройством файл изменений или резервную копию.
// Содержимое лежит в файловом хранилище, здесь только метаданные.
type SyncFile struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	SizeBytes int64     `json:"sizeBytes"`
	OwnerID   string    `json:"ownerId"`
	OwnerName string    `json:"ownerName"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// IsActive — можно ли этому человеку работать прямо сейчас.
func (u User) IsActive() bool { return u.Status == StatusActive }

var (
	ErrNotFound       = errors.New("not found")
	ErrLoginTaken     = errors.New("login already taken")
	ErrBadCredentials = errors.New("invalid login or password")
	ErrForbidden      = errors.New("forbidden")

	// ErrAlreadyInFamily — человек вводит код собственной семьи.
	ErrAlreadyInFamily = errors.New("already in this family")
	// ErrHasOwnMembers — к нему самому уже кто-то присоединился, и уходя он
	// оставил бы этих людей без главного.
	ErrHasOwnMembers = errors.New("cannot join while others follow you")
	// ErrPendingApproval — доступ ещё не подтверждён главным.
	ErrPendingApproval = errors.New("waiting for approval")
	// ErrAccountExists — счёт с таким идентификатором в семье уже заведён.
	ErrAccountExists = errors.New("account already exists")
)

// Attachment — файл, прикреплённый к операции. PublicKey попадает в ссылку,
// которая сохраняется в заметке операции и открывается без авторизации.
type Attachment struct {
	ID        string    `json:"id"`
	PublicKey string    `json:"publicKey"`
	Name      string    `json:"name"`
	MimeType  string    `json:"mimeType"`
	SizeBytes int64     `json:"sizeBytes"`
	CreatedAt time.Time `json:"createdAt"`
}

// Comment — сообщение в обсуждении конкретной операции. Главный спрашивает,
// автор операции отвечает, оба видят переписку прямо в записи.
type Comment struct {
	ID            string    `json:"id"`
	TransactionPk string    `json:"transactionPk"`
	AuthorID      string    `json:"authorId"`
	AuthorName    string    `json:"authorName"`
	Body          string    `json:"body"`
	CreatedAt     time.Time `json:"createdAt"`
	IsRead        bool      `json:"isRead"`
}
