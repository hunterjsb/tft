package riot

func GetSummonerByPUUID(platform, puuid string) (*Summoner, error) {
	var summoner Summoner
	if err := get(platformHost(platform)+"/tft/summoner/v1/summoners/by-puuid/"+puuid, &summoner); err != nil {
		return nil, err
	}
	return &summoner, nil
}
