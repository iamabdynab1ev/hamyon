package repository

import (
	"context"
	"fmt"

	"hamyon/internal/domain"
)

const maxCommentsPerRequest = 200

// AddComment записывает сообщение в обсуждение операции. Семья берётся из того,
// кто пишет, поэтому оставить сообщение в чужой семье нельзя.
func (r *Repository) AddComment(ctx context.Context, familyID, userID, transactionPk, body string) (domain.Comment, error) {
	comment := domain.Comment{TransactionPk: transactionPk, AuthorID: userID, Body: body}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO transaction_comments (family_id, transaction_pk, author_id, body)
		 VALUES ($1, $2, $3, $4)
		 RETURNING id, created_at,
		           (SELECT name FROM users WHERE id = $3)`,
		familyID, transactionPk, userID, body,
	).Scan(&comment.ID, &comment.CreatedAt, &comment.AuthorName)
	if err != nil {
		return domain.Comment{}, fmt.Errorf("repository add comment: %w", err)
	}

	// Своё сообщение прочитанным считается сразу: непрочитанным оно должно быть
	// только у остальных.
	if _, err := r.pool.Exec(ctx,
		`INSERT INTO comment_reads (user_id, comment_id) VALUES ($1, $2)
		 ON CONFLICT DO NOTHING`,
		userID, comment.ID,
	); err != nil {
		return domain.Comment{}, fmt.Errorf("repository mark own comment read: %w", err)
	}

	comment.IsRead = true
	return comment, nil
}

// Comments возвращает обсуждение одной операции по порядку.
func (r *Repository) Comments(ctx context.Context, familyID, userID, transactionPk string) ([]domain.Comment, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT c.id, c.transaction_pk, c.author_id, u.name, c.body, c.created_at,
		        (r.user_id IS NOT NULL) AS is_read
		   FROM transaction_comments c
		   JOIN users u ON u.id = c.author_id
		   LEFT JOIN comment_reads r ON r.comment_id = c.id AND r.user_id = $2
		  WHERE c.family_id = $1 AND c.transaction_pk = $3
		  ORDER BY c.created_at
		  LIMIT $4`,
		familyID, userID, transactionPk, maxCommentsPerRequest,
	)
	if err != nil {
		return nil, fmt.Errorf("repository comments: %w", err)
	}
	defer rows.Close()

	return scanComments(rows)
}

// UnreadComments — то, что написали другие и чего я ещё не видел. Из этого
// приложение строит значок с числом и список обсуждений.
func (r *Repository) UnreadComments(ctx context.Context, familyID, userID string) ([]domain.Comment, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT c.id, c.transaction_pk, c.author_id, u.name, c.body, c.created_at, FALSE
		   FROM transaction_comments c
		   JOIN users u ON u.id = c.author_id
		   LEFT JOIN comment_reads r ON r.comment_id = c.id AND r.user_id = $2
		  WHERE c.family_id = $1
		    AND c.author_id <> $2
		    AND r.user_id IS NULL
		  ORDER BY c.created_at DESC
		  LIMIT $3`,
		familyID, userID, maxCommentsPerRequest,
	)
	if err != nil {
		return nil, fmt.Errorf("repository unread comments: %w", err)
	}
	defer rows.Close()

	return scanComments(rows)
}

// MarkCommentsRead помечает прочитанным обсуждение одной операции.
func (r *Repository) MarkCommentsRead(ctx context.Context, familyID, userID, transactionPk string) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO comment_reads (user_id, comment_id)
		 SELECT $2, c.id FROM transaction_comments c
		  WHERE c.family_id = $1 AND c.transaction_pk = $3
		 ON CONFLICT DO NOTHING`,
		familyID, userID, transactionPk,
	)
	if err != nil {
		return fmt.Errorf("repository mark comments read: %w", err)
	}
	return nil
}

type commentRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

func scanComments(rows commentRows) ([]domain.Comment, error) {
	comments := make([]domain.Comment, 0, 16)
	for rows.Next() {
		var comment domain.Comment
		if err := rows.Scan(&comment.ID, &comment.TransactionPk, &comment.AuthorID,
			&comment.AuthorName, &comment.Body, &comment.CreatedAt, &comment.IsRead); err != nil {
			return nil, fmt.Errorf("repository scan comment: %w", err)
		}
		comments = append(comments, comment)
	}
	return comments, rows.Err()
}

// EditComment правит своё сообщение. Чужое править нельзя: иначе можно было бы
// переписать чужой ответ и предъявить его как сказанное.
func (r *Repository) EditComment(ctx context.Context, familyID, userID, commentID, body string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE transaction_comments SET body = $4
		  WHERE id = $1 AND family_id = $2 AND author_id = $3`,
		commentID, familyID, userID, body)
	if err != nil {
		return fmt.Errorf("repository edit comment: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteComment убирает своё сообщение.
func (r *Repository) DeleteComment(ctx context.Context, familyID, userID, commentID string) error {
	tag, err := r.pool.Exec(ctx,
		`DELETE FROM transaction_comments
		  WHERE id = $1 AND family_id = $2 AND author_id = $3`,
		commentID, familyID, userID)
	if err != nil {
		return fmt.Errorf("repository delete comment: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
