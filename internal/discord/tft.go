package discord

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/hunterjsb/tft/internal/analysis"
	"github.com/hunterjsb/tft/internal/riot"
)

// handleTFTRecentCommand handles the /tftrecent command
func (b *DiscordBot) handleTFTRecentCommand(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	}); err != nil {
		fmt.Printf("Error acknowledging interaction: %v\n", err)
		return
	}

	playerResult, err := b.LookupPlayer(s, i)
	if err != nil {
		return // Error already sent to Discord
	}

	count := 5
	for _, option := range i.ApplicationCommandData().Options {
		if option.Name == "count" {
			if n := int(option.IntValue()); n >= 1 && n <= 10 {
				count = n
			}
		}
	}

	matchIDs, err := riot.GetTFTMatchIDsByPUUID(playerResult.Platform, playerResult.Account.PUUID, 0, count)
	if err != nil {
		b.sendError(s, i, "API Error", "Error fetching match history from Riot API")
		return
	}
	if len(matchIDs) == 0 {
		b.sendError(s, i, "No Games Found", fmt.Sprintf("No TFT games found for `%s`", playerResult.GetDisplayName()))
		return
	}

	embed := b.formatTFTMatches(playerResult, matchIDs)
	if _, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Embeds: &[]*discordgo.MessageEmbed{embed},
	}); err != nil {
		fmt.Printf("Error editing interaction response: %v\n", err)
	}
}

// formatTFTMatches formats TFT match data into a single embed
func (b *DiscordBot) formatTFTMatches(playerResult *PlayerLookupResult, matchIDs []string) *discordgo.MessageEmbed {
	var games []GameData
	placements, topFours := 0, 0
	for _, matchID := range matchIDs {
		match, err := riot.GetTFTMatchByID(matchID)
		if err != nil {
			continue
		}
		player := match.Participant(playerResult.Account.PUUID)
		if player == nil {
			continue
		}

		placements += player.Placement
		if player.Placement <= 4 {
			topFours++
		}
		games = append(games, GameData{
			Placement: player.Placement,
			Level:     player.Level,
			Traits:    player.Traits,
			Units:     player.Units,
		})
	}

	if len(games) == 0 {
		return &discordgo.MessageEmbed{
			Title:       "Error",
			Description: "Could not load match data",
			Color:       0xff0000,
		}
	}

	avgPlacement := float64(placements) / float64(len(games))
	top4Rate := float64(topFours) / float64(len(games)) * 100

	return &discordgo.MessageEmbed{
		Title: "Recent TFT Games",
		Color: b.getColorByPerformance(avgPlacement),
		Author: &discordgo.MessageEmbedAuthor{
			Name:    playerResult.GetDisplayName(),
			IconURL: playerResult.GetProfileIconURL(),
		},
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "Performance",
				Value:  fmt.Sprintf("Avg: #%.1f\nTop4: %.0f%%\nLevel: %d", avgPlacement, top4Rate, playerResult.GetSummonerLevel()),
				Inline: true,
			},
			{
				Name:   "Recent Games",
				Value:  strings.Join(b.generateAllCompNames(games), "\n"),
				Inline: true,
			},
		},
		Timestamp: time.Now().Format(time.RFC3339),
	}
}

// getColorByPerformance returns color based on average placement
func (b *DiscordBot) getColorByPerformance(avgPlacement float64) int {
	switch {
	case avgPlacement <= 2.5:
		return 0xffd700 // Gold
	case avgPlacement <= 4.0:
		return 0x00ff00 // Green
	case avgPlacement <= 5.5:
		return 0xffaa00 // Orange
	default:
		return 0xff0000 // Red
	}
}

// generateAllCompNames returns one "#placement Llevel comp" line per game,
// naming all the comps in a single LLM call.
func (b *DiscordBot) generateAllCompNames(games []GameData) []string {
	// Without the LLM, a comp is named after its first active trait.
	names := make([]string, len(games))
	for i, game := range games {
		names[i] = "Unknown"
		for _, trait := range game.Traits {
			if trait.TierCurrent > 0 {
				names[i] = analysis.CleanName(trait.Name)
				break
			}
		}
	}

	if b.OpenAI != nil && len(games) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()

		if response, err := b.OpenAI.GenerateResponse(ctx, compNamePrompt(games)); err == nil {
			lines := strings.Split(strings.TrimSpace(response), "\n")
			for i := range names {
				names[i] = "Unknown"
				if i >= len(lines) {
					continue
				}
				name := strings.TrimSpace(lines[i])
				// The model sometimes echoes the "Game N:" label.
				if _, rest, found := strings.Cut(name, ":"); found {
					name = strings.TrimSpace(rest)
				}
				if len(name) > 15 {
					name = name[:15]
				}
				if name != "" {
					names[i] = name
				}
			}
		}
	}

	result := make([]string, len(games))
	for i, game := range games {
		result[i] = fmt.Sprintf("#%d L%d %s", game.Placement, game.Level, names[i])
	}
	return result
}

func compNamePrompt(games []GameData) string {
	var prompt strings.Builder
	prompt.WriteString("Create short 2-3 word TFT comp names. Include carry champion names when relevant. Respond with just the names, one per line:\n\n")

	for i, game := range games {
		fmt.Fprintf(&prompt, "Game %d:\n", i+1)

		var activeTraits []string
		for _, trait := range game.Traits {
			if trait.TierCurrent > 0 {
				activeTraits = append(activeTraits, fmt.Sprintf("%s%d", analysis.CleanName(trait.Name), trait.TierCurrent))
			}
		}
		fmt.Fprintf(&prompt, "Traits: %s\n", strings.Join(activeTraits, ", "))

		var keyChamps []string
		for _, unit := range game.Units {
			if unit.Tier >= 2 {
				keyChamps = append(keyChamps, fmt.Sprintf("%s%d", analysis.CleanName(unit.CharacterID), unit.Tier))
			}
		}
		if len(keyChamps) > 0 {
			fmt.Fprintf(&prompt, "Key Champions: %s\n", strings.Join(keyChamps, ", "))
		}
		prompt.WriteString("\n")
	}

	prompt.WriteString("Examples: 'Jinx Sniper', 'Smolder Carry', 'Reroll Bruiser', 'Fast 9', 'Flex Board'. Focus on main carry champions.")
	return prompt.String()
}

// handleLastGameCommand handles the /lastgame command
func (b *DiscordBot) handleLastGameCommand(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	}); err != nil {
		fmt.Printf("Error acknowledging interaction: %v\n", err)
		return
	}

	playerResult, err := b.LookupPlayer(s, i)
	if err != nil {
		return // Error already sent to Discord
	}

	matchIDs, err := riot.GetTFTMatchIDsByPUUID(playerResult.Platform, playerResult.Account.PUUID, 0, 1)
	if err != nil {
		b.sendError(s, i, "API Error", "Error fetching match history from Riot API")
		return
	}
	if len(matchIDs) == 0 {
		b.sendError(s, i, "No Games Found", fmt.Sprintf("No TFT games found for `%s`", playerResult.GetDisplayName()))
		return
	}

	embed := b.formatLastGame(playerResult, matchIDs[0])
	if _, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
		Embeds: &[]*discordgo.MessageEmbed{embed},
	}); err != nil {
		fmt.Printf("Error editing interaction response: %v\n", err)
	}
}

// formatLastGame formats detailed info for a single TFT match
func (b *DiscordBot) formatLastGame(playerResult *PlayerLookupResult, matchID string) *discordgo.MessageEmbed {
	match, err := riot.GetTFTMatchByID(matchID)
	if err != nil {
		return &discordgo.MessageEmbed{
			Title:       "Error",
			Description: "Could not load match data",
			Color:       0xff0000,
		}
	}

	player := match.Participant(playerResult.Account.PUUID)
	if player == nil {
		return &discordgo.MessageEmbed{
			Title:       "Error",
			Description: "Player not found in match",
			Color:       0xff0000,
		}
	}

	gameTime := time.Unix(match.Info.GameCreation/1000, 0)
	duration := int(match.Info.GameLength)

	return &discordgo.MessageEmbed{
		Title: fmt.Sprintf("%s #%d • L%d • %dm %ds", b.getPlacementEmoji(player.Placement), player.Placement, player.Level, duration/60, duration%60),
		Color: b.getColorByPerformance(float64(player.Placement)),
		Author: &discordgo.MessageEmbedAuthor{
			Name:    playerResult.GetDisplayName(),
			IconURL: playerResult.GetProfileIconURL(),
		},
		Description: b.generateGameAnalysis(match.Info.TftSetNumber, player),
		Thumbnail: &discordgo.MessageEmbedThumbnail{
			URL: b.getMainCarryIcon(player.Units),
		},
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "Key Champions",
				Value:  b.formatKeyChampions(player.Units),
				Inline: false,
			},
		},
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("%s • %d dmg • %d gold", gameTime.Format("Jan 2 3:04PM"), player.TotalDamageToPlayers, player.GoldLeft),
		},
	}
}

// getPlacementEmoji returns emoji based on placement
func (b *DiscordBot) getPlacementEmoji(placement int) string {
	switch placement {
	case 1:
		return "🥇"
	case 2:
		return "🥈"
	case 3:
		return "🥉"
	case 4:
		return "🟢"
	default:
		return "🔴"
	}
}

// generateGameAnalysis asks the LLM for a two-sentence read of one game.
func (b *DiscordBot) generateGameAnalysis(setNumber int, player *riot.ParticipantDto) string {
	var prompt strings.Builder
	fmt.Fprintf(&prompt, "Describe this TFT Set %d game in 1-2 short sentences. Bold key units/items. Focus on build and lobby performance:\n\n", setNumber)
	fmt.Fprintf(&prompt, "#%d/8, Lvl %d, %d dmg\n", player.Placement, player.Level, player.TotalDamageToPlayers)

	// Gold-tier traits lead: they define the comp.
	var traits []string
	for _, trait := range player.Traits {
		if trait.TierCurrent == 0 {
			continue
		}
		label := fmt.Sprintf("%s%d", analysis.CleanName(trait.Name), trait.TierCurrent)
		if trait.Style >= 3 {
			traits = append([]string{label}, traits...)
		} else {
			traits = append(traits, label)
		}
	}
	if len(traits) > 0 {
		fmt.Fprintf(&prompt, "Traits: %s\n", strings.Join(traits, ", "))
	}

	var units []string
	for _, unit := range player.Units {
		if unit.Tier >= 2 || len(unit.ItemNames) >= 2 {
			units = append(units, formatUnit(unit, "%s★%d", "(%s)", ","))
		}
	}
	if len(units) > 0 {
		fmt.Fprintf(&prompt, "Key Units: %s\n", strings.Join(units[:min(4, len(units))], ", "))
	}

	prompt.WriteString("\nBe concise. Bold important units/items using **bold**.")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	analysisText, err := b.OpenAI.GenerateResponse(ctx, prompt.String())
	if err != nil {
		fmt.Printf("AI Analysis error: %v\n", err)
		return "Analysis failed"
	}

	analysisText = strings.TrimSpace(analysisText)
	if len(analysisText) > 180 {
		analysisText = analysisText[:177] + "..."
	}
	return analysisText
}

// formatUnit renders a unit and its items, e.g. "Jinx★2(Deathblade,RedBuff)".
func formatUnit(unit riot.UnitDto, nameFormat, itemsFormat, itemSeparator string) string {
	text := fmt.Sprintf(nameFormat, analysis.CleanName(unit.CharacterID), unit.Tier)
	if len(unit.ItemNames) == 0 {
		return text
	}
	items := make([]string, len(unit.ItemNames))
	for i, name := range unit.ItemNames {
		items[i] = analysis.CleanName(name)
	}
	return text + fmt.Sprintf(itemsFormat, strings.Join(items, itemSeparator))
}

// getMainCarryIcon returns the icon of the unit the board was built around.
func (b *DiscordBot) getMainCarryIcon(units []riot.UnitDto) string {
	carry, ok := analysis.MainCarry(units)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%s/champion/%s.png", ddragon, analysis.CleanName(carry.CharacterID))
}

// formatKeyChampions lists up to four units, three-stars before two-stars.
func (b *DiscordBot) formatKeyChampions(units []riot.UnitDto) string {
	var champs []string
	for tier := 3; tier >= 2; tier-- {
		for _, unit := range units {
			if unit.Tier == tier && len(champs) < 4 {
				champs = append(champs, formatUnit(unit, "**%s**★%d", " [%s]", ", "))
			}
		}
	}
	if len(champs) == 0 {
		return "No key champions"
	}
	return strings.Join(champs, " • ")
}
