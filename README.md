# TFT
[![Go](https://github.com/hunterjsb/tft/actions/workflows/go.yml/badge.svg?branch=master&event=push)](https://github.com/hunterjsb/tft/actions/workflows/go.yml)

Teamfight Tactics analysis from the Riot API. Today it is a Discord bot; a web app is next.

## Layout

| Path | What it holds |
| --- | --- |
| `cmd/discordbot` | The bot's entry point |
| `internal/riot` | Riot API client: accounts, summoners, match history, live games |
| `internal/analysis` | Player and lobby profiles built from match history |
| `internal/discord` | Slash commands and their embeds |
| `internal/dotenv` | `.env` loader |

## Setup

Copy `.env.example` to `.env` and fill in:

- `RIOT_API_KEY`: needed by everything
- `DISCORD_TOKEN` and `OPENAI_API_KEY`: needed by the bot only

## Run

```
go run ./cmd/discordbot
```

Commands: `/tftrecent`, `/lastgame`, `/playstyle`, `/lobby` (each takes a Riot ID) and `/chat`.

## Test

```
go test ./...
```

Tests that call the live API skip themselves when `RIOT_API_KEY` is unset.

## What the Riot key allows

The key is a personal product key scoped to TFT. It does not expire.

- **Methods:** `tft-match-v1`, `tft-summoner-v1`, `tft-league-v1`, `tft-status-v1`, `account-v1` and `spectator-tft-v5`. Nothing else under `/lol/` answers.
- **Rate limit:** 20 requests per second and 100 per 2 minutes across the whole app. Nothing here paces requests yet, so a cold `/lobby` (8 players × 20 games) runs past it.
- **Live data:** the spectator call says who is in a game and how long it has run. Boards, gold, health and items exist only in the match record, after the game ends.
- **Routing:** match history lives on a continent host (`americas`, `europe`, `asia`, `sea`). The wrong one answers 200 with an empty list, not an error.
- **Ids:** traits, units and items come as internal ids whose shape changes each set (`TFT15_Jinx`, `DA_18_Yorick`). `analysis.CleanName` strips the markers; display names would need Riot's static data.
