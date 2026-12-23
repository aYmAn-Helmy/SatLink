package main

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Manual signal finder, only called from the explicit Apply button.
func tunePacket(c cmd) (string, error) {
	if c.Freq < 3000 || c.Freq > 13000 || c.Rate < 100 || c.Rate > 65000 || c.Angle < 0 || c.Angle > 1800 || (c.Pol != "H" && c.Pol != "V") {
		return "", errors.New("راجع التردد ومعدل الترميز وموضع القمر.")
	}
	west := 0
	if c.West {
		west = 1
	}
	vertical := 0
	if c.Pol == "V" {
		vertical = 1
	}
	body := fmt.Sprintf("{\"request\":\"402\",\"sat_angle\":%d,\"sat_direction\":%d,\"cur_tuned_freq\":%d,\"request_sym\":%d,\"vertical_polor\":%d,\"lnb_type_string\":\"Universal\",\"lnb_type_index\":0,\"lnb_power_string\":\"On\",\"lnb_power_index\":1,\"22K_string\":\"Auto\",\"22K_index\":0,\"diseqc10_string\":\"None\",\"diseqc10_index\":0}", c.Angle, west, c.Freq, c.Rate, vertical)
	return body, nil
}
func (a *app) tune(ctx context.Context, c cmd) (dict, error) {
	packet, err := tunePacket(c)
	if err != nil {
		return nil, err
	}
	if a.deck.stop() {
		a.dev.ask(ctx, 1012, "")
	}
	_, err = a.dev.ask(ctx, 402, packet)
	if err != nil && err != errNoReply {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(450 * time.Millisecond):
	}
	answer, err := a.dev.ask(ctx, 403, "")
	if err != nil {
		return nil, err
	}
	return dict{"value": parseSignal(answer)}, nil
}
