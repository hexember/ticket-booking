package hold

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

// ConfirmBegin checks the seats are still this user's and makes sure the
// timer cannot run out during the Postgres write. It returns ErrExpired if
// the hold is gone or belongs to someone else.
func (s *Service) ConfirmBegin(ctx context.Context, holdID string, userID int64) (showID int64, seatIDs []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	res, err := confirmBeginScript.Run(ctx, s.rdb, []string{s.prefix}, holdID, userID, s.Grace.Milliseconds()).StringSlice()
	if err != nil {
		return 0, nil, fmt.Errorf("confirm begin: %w", err)
	}
	if res[0] != "OK" {
		return 0, nil, ErrExpired
	}
	if showID, err = strconv.ParseInt(res[1], 10, 64); err != nil {
		return 0, nil, err
	}
	err = json.Unmarshal([]byte(res[2]), &seatIDs)
	return showID, seatIDs, err
}

// ConfirmFinish records how the Postgres write went. It is safe to repeat.
func (s *Service) ConfirmFinish(ctx context.Context, holdID string, booked bool) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	result := "failed"
	if booked {
		result = "booked"
	}
	if err := confirmFinishScript.Run(ctx, s.rdb, []string{s.prefix}, holdID, result).Err(); err != nil {
		return fmt.Errorf("confirm finish: %w", err)
	}
	return nil
}
