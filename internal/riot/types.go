package riot

// Account and Summoner Types

type Account struct {
	PUUID    string `json:"puuid"`
	GameName string `json:"gameName"`
	TagLine  string `json:"tagLine"`
}

type Summoner struct {
	PUUID         string `json:"puuid"`
	ProfileIconID int    `json:"profileIconId"`
	RevisionDate  int64  `json:"revisionDate"`
	SummonerLevel int    `json:"summonerLevel"`
}

type LeagueEntry struct {
	QueueType    string `json:"queueType"` // "RANKED_TFT", "RANKED_TFT_DOUBLE_UP"
	Tier         string `json:"tier"`
	Rank         string `json:"rank"`
	LeaguePoints int    `json:"leaguePoints"`
}

// TFT Match API Types

type MatchDto struct {
	Metadata MetadataDto `json:"metadata"`
	Info     InfoDto     `json:"info"`
}

// Participant returns the player's entry in the match, or nil if they were not in it.
func (m *MatchDto) Participant(puuid string) *ParticipantDto {
	for i := range m.Info.Participants {
		if m.Info.Participants[i].PUUID == puuid {
			return &m.Info.Participants[i]
		}
	}
	return nil
}

type MetadataDto struct {
	DataVersion  string   `json:"data_version"`
	MatchID      string   `json:"match_id"`
	Participants []string `json:"participants"`
}

type InfoDto struct {
	EndOfGameResult   string           `json:"endOfGameResult"`
	GameCreation      int64            `json:"gameCreation"`
	GameID            int64            `json:"gameId"`
	GameDatetime      int64            `json:"game_datetime"`
	GameLength        float64          `json:"game_length"`
	GameVersion       string           `json:"game_version"`
	GameVariation     string           `json:"game_variation"` // Deprecated
	MapID             int              `json:"mapId"`
	Participants      []ParticipantDto `json:"participants"`
	QueueID           int              `json:"queue_id"`
	QueueIDDeprecated int              `json:"queueId"` // Deprecated
	TftGameType       string           `json:"tft_game_type"`
	TftSetCoreName    string           `json:"tft_set_core_name"`
	TftSetNumber      int              `json:"tft_set_number"`
}

type ParticipantDto struct {
	Companion            CompanionDto `json:"companion"`
	GoldLeft             int          `json:"gold_left"`
	LastRound            int          `json:"last_round"`
	Level                int          `json:"level"`
	Placement            int          `json:"placement"`
	PlayersEliminated    int          `json:"players_eliminated"`
	PUUID                string       `json:"puuid"`
	RiotIDGameName       string       `json:"riotIdGameName"`
	RiotIDTagline        string       `json:"riotIdTagline"`
	TimeEliminated       float64      `json:"time_eliminated"`
	TotalDamageToPlayers int          `json:"total_damage_to_players"`
	Traits               []TraitDto   `json:"traits"`
	Units                []UnitDto    `json:"units"`
	Win                  bool         `json:"win"`
}

type CompanionDto struct {
	ContentID string `json:"content_ID"`
	ItemID    int    `json:"item_ID"`
	SkinID    int    `json:"skin_ID"`
	Species   string `json:"species"`
}

type TraitDto struct {
	Name        string `json:"name"`
	NumUnits    int    `json:"num_units"`
	Style       int    `json:"style"`
	TierCurrent int    `json:"tier_current"`
	TierTotal   int    `json:"tier_total"`
}

type UnitDto struct {
	CharacterID string   `json:"character_id"`
	ItemNames   []string `json:"itemNames"`
	Chosen      string   `json:"chosen"`
	Name        string   `json:"name"`
	Rarity      int      `json:"rarity"`
	Tier        int      `json:"tier"`
}

// Spectator TFT v5 Types

type CurrentGameInfo struct {
	GameID            int64                    `json:"gameId"`
	GameType          string                   `json:"gameType"`
	GameStartTime     int64                    `json:"gameStartTime"`
	MapID             int64                    `json:"mapId"`
	GameLength        int64                    `json:"gameLength"`
	PlatformID        string                   `json:"platformId"`
	GameMode          string                   `json:"gameMode"`
	BannedChampions   []BannedChampion         `json:"bannedChampions"`
	GameQueueConfigID int64                    `json:"gameQueueConfigId"`
	Observers         Observer                 `json:"observers"`
	Participants      []CurrentGameParticipant `json:"participants"`
}

type BannedChampion struct {
	PickTurn   int   `json:"pickTurn"`
	ChampionID int64 `json:"championId"`
	TeamID     int64 `json:"teamId"`
}

type Observer struct {
	EncryptionKey string `json:"encryptionKey"`
}

type CurrentGameParticipant struct {
	ChampionID             int64                     `json:"championId"`
	Perks                  Perks                     `json:"perks"`
	ProfileIconID          int64                     `json:"profileIconId"`
	TeamID                 int64                     `json:"teamId"`
	PUUID                  string                    `json:"puuid"`
	Spell1ID               int64                     `json:"spell1Id"`
	Spell2ID               int64                     `json:"spell2Id"`
	GameCustomizationItems []GameCustomizationObject `json:"gameCustomizationObjects"`
}

type Perks struct {
	PerkIds      []int64 `json:"perkIds"`
	PerkStyle    int64   `json:"perkStyle"`
	PerkSubStyle int64   `json:"perkSubStyle"`
}

type GameCustomizationObject struct {
	Category string `json:"category"`
	Content  string `json:"content"`
}
