package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/hexember/ticket-booking/ticket-apis/internal/auth"
)

// smsTestCommand sends one real SMS, which costs money. Only Suneel runs it.
func smsTestCommand(ctx context.Context, cfg config, args []string) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New("usage: make sms-test PHONE=98XXXXXXXX")
	}
	if cfg.AakashToken == "" {
		return errors.New("AAKASH_SMS_TOKEN is empty: set it in .env")
	}
	phone := "+977" + args[0]
	if err := auth.CheckPhone(phone); err != nil {
		return err
	}
	code, err := auth.NewCode()
	if err != nil {
		return err
	}
	if err := auth.NewAakashSender(cfg.AakashURL, cfg.AakashToken).Send(ctx, phone, auth.CodeMessage(code)); err != nil {
		return err
	}
	fmt.Println("sms-test: accepted for", auth.MaskPhone(phone), "- check that it arrives")
	return nil
}
