# TFT
[![Go](https://github.com/hunterjsb/tft/actions/workflows/go.yml/badge.svg?branch=master&event=push)](https://github.com/hunterjsb/tft/actions/workflows/go.yml)

Teamfight Tactics analysis from the Riot API: a web page of your own match history, and a Discord bot.

## Layout

| Path | What it holds |
| --- | --- |
| `cmd/web` | The web app's entry point |
| `cmd/discordbot` | The bot's entry point |
| `internal/riot` | Riot API client: accounts, ranks, match history, live games, rate limiting |
| `internal/store` | Finished matches kept on disk as Riot sent them |
| `internal/meta` | MetaTFT's comp model, and which meta comp a final board is |
| `internal/static` | Display names and icons for units, traits and items |
| `internal/analysis` | Game history, player and lobby profiles built from matches |
| `internal/web` | The history and lobby pages |
| `internal/discord` | Slash commands and their embeds |
| `internal/dotenv` | `.env` loader |

## Setup

Copy `.env.example` to `.env` and fill in:

- `RIOT_API_KEY`: needed by everything
- `DISCORD_TOKEN` and `OPENAI_API_KEY`: needed by the bot only

## Run the web app

```
go run ./cmd/web
```

Then open http://127.0.0.1:8377. Flags: `-player name#tag` (default `mubs#NA1`), `-addr`, `-data`.

The first start downloads the player's whole match history, which the rate limit holds to about 50 matches a minute; the page fills in as it goes. After that it checks for new games every two minutes. Matches are kept under `~/.local/share/tft` and are never fetched twice.

The page shows one mode and set at a time: games, average placement, top-4 and win rates, a rolling placement trend, the placement distribution and the list of games.

For the current set it also names each final board after the meta comp it is closest to, and tallies the comps played. The comps come from [MetaTFT](https://www.metatft.com/comps), fetched once a day from the same endpoints its site uses; these are undocumented and may change.

### Lobby

http://127.0.0.1:8377/lobby puts the eight players of a lobby side by side: the live game when one is on, otherwise the last game played. For each player it fetches their last 20 games and shows which units they carry with and how often ("likely carry"), the items they usually put on the first, whether they mostly reroll or level, and their recent games as a strip of carries and places. The full boards open on request.

A board's carries are the one or two units holding its damage items, with a three-star favoured; a tank with three items is not a carry. This replaced MetaTFT's comp names on this page: its clustering has no comp built on Mama Beak, so those boards were scattered over three unrelated names.

A cold lobby is about 150 requests, so the last histories arrive after the two-minute rate limit window turns over. For a finished game the forecast is the one that stood going in, shown next to what each player actually played; it is a read on tendencies, not a prediction.

Names and icons come from [CommunityDragon](https://www.communitydragon.org/), refetched every three days. Riot's match records carry no augments, so the page has none to show.

## Run the bot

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
- **Rate limit:** 20 requests per second and 100 per 2 minutes, counted per host and shared by every process using the key. The client paces itself under both and waits out a 429, so a cold `/lobby` (8 players × 20 games) takes a few minutes rather than failing.
- **PUUIDs belong to the key:** Riot encrypts player ids per API key, so stored matches and `players.json` only line up with the key that fetched them.
- **Live data:** the spectator call says who is in a game and how long it has run. Boards, gold, health and items exist only in the match record, after the game ends.
- **Routing:** match history lives on a continent host (`americas`, `europe`, `asia`, `sea`). The wrong one answers 200 with an empty list, not an error.
- **Ids:** traits, units and items come as internal ids whose shape changes each set (`TFT15_Jinx`, `DA_18_Yorick`). `analysis.CleanName` strips the markers; display names would need Riot's static data.
