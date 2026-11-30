package discord

import (
	"strings"
	"testing"
)

func TestFormatRecentFormKeepsNewestEight(t *testing.T) {
	bot := &DiscordBot{}

	// Ten games, oldest first: two 8ths, then eight 1sts.
	form := bot.formatRecentForm([]int{8, 8, 1, 1, 1, 1, 1, 1, 1, 1})

	if strings.Contains(form, "8") || strings.Count(form, "1") != 8 {
		t.Errorf("form = %q; want only the eight newest games", form)
	}
}
