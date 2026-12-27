package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/townseed/townseed/services/wallet/internal/application"
	"github.com/townseed/townseed/services/wallet/internal/domain"
)

const accountColumns = "id, kind, coalesce(player_id, ''), balance, held"

func scanAccount(row pgx.CollectableRow) (domain.Account, error) {
	var a domain.Account
	err := row.Scan(&a.ID, &a.Owner.Kind, &a.Owner.PlayerID, &a.Balance, &a.Held)
	return a, err
}

func (s *Store) GetAccount(ctx context.Context, player domain.PlayerID) (domain.Account, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+accountColumns+" FROM accounts WHERE player_id = $1", player)
	if err != nil {
		return domain.Account{}, err
	}
	account, err := pgx.CollectExactlyOneRow(rows, scanAccount)
	if errors.Is(err, pgx.ErrNoRows) {
		return account, application.ErrAccountNotFound
	}
	return account, err
}

func (s *Store) ListTransactions(ctx context.Context, player domain.PlayerID, before int64, limit int) ([]application.Transaction, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT l.id, CASE WHEN l.to_account = a.id THEN l.amount ELSE -l.amount END, l.reason, l.occurred_at
		FROM accounts a JOIN ledger_entries l ON a.id IN (l.from_account, l.to_account)
		WHERE a.player_id = $1 AND ($2 = 0 OR l.id < $2)
		ORDER BY l.id DESC LIMIT $3`, player, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[application.Transaction])
}

func (t transaction) AddPlayerAccount(ctx context.Context, player domain.PlayerID) (bool, error) {
	tag, err := t.tx.Exec(ctx, "INSERT INTO accounts (kind, player_id) VALUES ('player', $1) ON CONFLICT DO NOTHING", player)
	return tag.RowsAffected() == 1, err
}

func (t transaction) LockAccounts(ctx context.Context, owners ...domain.Owner) (map[domain.Owner]*domain.Account, error) {
	operator, players := false, []string{}
	for _, owner := range owners {
		if owner == domain.Operator {
			operator = true
		} else {
			players = append(players, string(owner.PlayerID))
		}
	}
	// 常にIDの順でロックし、互いに支払い合っても待ち合わないようにする
	rows, err := t.tx.Query(ctx, "SELECT "+accountColumns+` FROM accounts
		WHERE player_id = ANY($1) OR (kind = 'operator' AND $2) ORDER BY id FOR UPDATE`, players, operator)
	if err != nil {
		return nil, err
	}
	accounts, err := pgx.CollectRows(rows, scanAccount)
	if err != nil {
		return nil, err
	}
	found := make(map[domain.Owner]*domain.Account, len(accounts))
	for i := range accounts {
		found[accounts[i].Owner] = &accounts[i]
	}
	return found, nil
}

func (t transaction) SaveAccount(ctx context.Context, account domain.Account) error {
	_, err := t.tx.Exec(ctx, "UPDATE accounts SET balance = $2, held = $3 WHERE id = $1", account.ID, account.Balance, account.Held)
	return err
}

func (t transaction) AppendEntry(ctx context.Context, entry application.LedgerEntry) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO ledger_entries (from_account, to_account, amount, reason, hold_id, payout_id, event_id, occurred_at)
		VALUES ($1, $2, $3, $4, nullif($5, '')::uuid, nullif($6, '')::uuid, $7, $8)`,
		entry.From, entry.To, entry.Amount, entry.Reason, string(entry.HoldID), string(entry.PayoutID), entry.EventID, entry.OccurredAt)
	return err
}

func (t transaction) LockHold(ctx context.Context, id domain.HoldID) (domain.Hold, bool, error) {
	var h domain.Hold
	err := t.tx.QueryRow(ctx, `SELECT id::text, payer_id, payee_kind, payee_player_id, amount, purpose, status, reject_reason
		FROM holds WHERE id = $1 FOR UPDATE`, id).
		Scan(&h.ID, &h.Payer, &h.Payee.Kind, &h.Payee.PlayerID, &h.Amount, &h.Purpose, &h.Status, &h.RejectReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return h, false, nil
	}
	return h, err == nil, err
}

func (t transaction) AddHold(ctx context.Context, h domain.Hold) error {
	_, err := t.tx.Exec(ctx, `INSERT INTO holds (id, payer_id, payee_kind, payee_player_id, amount, purpose, status, reject_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		h.ID, h.Payer, h.Payee.Kind, h.Payee.PlayerID, h.Amount, h.Purpose, h.Status, h.RejectReason)
	return err
}

func (t transaction) SaveHoldStatus(ctx context.Context, hold domain.Hold) error {
	_, err := t.tx.Exec(ctx, "UPDATE holds SET status = $2 WHERE id = $1", hold.ID, hold.Status)
	return err
}

func (t transaction) FindPayout(ctx context.Context, id domain.PayoutID) (domain.Payout, bool, error) {
	var p domain.Payout
	err := t.tx.QueryRow(ctx, "SELECT id::text, player_id, amount, purpose FROM payouts WHERE id = $1", id).
		Scan(&p.ID, &p.Payee, &p.Amount, &p.Purpose)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

func (t transaction) AddPayout(ctx context.Context, p domain.Payout) error {
	_, err := t.tx.Exec(ctx, "INSERT INTO payouts (id, player_id, amount, purpose) VALUES ($1, $2, $3, $4)", p.ID, p.Payee, p.Amount, p.Purpose)
	return err
}
