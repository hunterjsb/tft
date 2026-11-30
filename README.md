# TFT
[![Go](https://github.com/hunterjsb/tft/actions/workflows/go.yml/badge.svg?branch=master&event=push)](https://github.com/hunterjsb/tft/actions/workflows/go.yml)

Discord bot for feeding Teamfight Tactics data into AI agents for post-game and live analysis.

## ⚠️ [WIP] Development
This project is in the early stages of development. It runs on a **personal Riot API key scoped to TFT**: it does not expire, but it only reaches the `tft-*`, `account-v1` and `spectator-tft-v5` methods, so nothing under `/lol/` other than the TFT spectator will answer.

## Setup
See `.env.example` for environment variables. They key ones are:
- RIOT_API_KEY
- DISCORD_TOKEN
- OPENAI_API_KEY

## Usage
`go run .` to start the bot.
