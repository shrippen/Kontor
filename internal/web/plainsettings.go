package web

const folderKey = `inbox|library|trash|artist_images|libraries: [^\n]*?: (?:library|trash)`

// settingWordings say what is wrong with kontor.yaml where only the words are
// left, as for settings taken back or on the page of health. An error at hand
// tells its sentence itself (settings.Fault). Those of settings.checkFolders
// name two folders by their keys.
var settingWordings = []wording{
	says("problem.set.broken", `kontor\.yaml does not work as it stands`),
	says("problem.set.in.backup", `backup lies in |(?:inbox|library|trash|artist_images|libraries: [^\n]*?) lies in backup`),
	says("problem.set.copy.first", `database_copy is the folder of the first copy`),
	says("problem.set.copy.in", `database_copy lies in `),
	says("problem.set.slow", `a disk does not answer`),
	says("problem.set.absolute", `[^:\n]+: need an absolute path`),
	says("problem.set.nested", `(?:`+folderKey+`) lies in (?:`+folderKey+`)$`),

	says("problem.set.sure", `sure: from `),
	says("problem.set.quiet", `quiet_for: at least `),
	says("problem.set.scan", `scan_every: at least `),
	says("problem.set.target", `loudness_target: from `),
	says("problem.set.answers", `answers_for, misses_for: `),
	says("problem.set.again", `search_again: `),
	says("problem.set.sources", `lyrics_sources: each once of `),
	says("problem.set.report", `report: `),
	says("problem.set.hours", `need two different times|need hours such as`),

	says("problem.set.status", `prefer_release: status: `),
	says("problem.set.format", `prefer_release: format: `),
	says("problem.set.country", `prefer_release: country: `),
	says("problem.set.date", `prefer_release: date: `),

	says("problem.set.navidrome.login", `navidrome: the address must not hold a user`),
	says("problem.set.navidrome", `navidrome: need an address`),
	says("problem.set.navidrome.library", `navidrome_library: more than 0`),
	says("problem.set.mb.url", `musicbrainz: url: `),
	says("problem.set.mb.public", `musicbrainz: per_second: musicbrainz\.org allows 1`),
	says("problem.set.mb.pace", `musicbrainz: per_second: `),
	says("problem.set.place", `(?:line \d+: )?concerts: (?:needs|expects) latitude`),
	says("problem.set.latitude", `concerts: latitude: `),
	says("problem.set.longitude", `concerts: longitude: `),
	says("problem.set.radius", `concerts: radius_km: `),

	says("problem.set.proxy.all", `trusted_proxies: `+quoted+` would trust every address`),
	says("problem.set.proxy", `trusted_proxies: need an address or a network`),
	says("problem.set.oidc", `oidc: needs issuer, client_id and url together`),
	says("problem.set.issuer", `oidc: issuer: `),
	says("problem.set.url", `oidc: url: `),

	says("problem.set.lib.name", `libraries: each needs a name`),
	says("problem.set.lib.slash", `libraries: [^\n]*?: a name has no /`),
	says("problem.set.lib.twice", `libraries: two are named `),
	says("problem.set.lib.kind", `libraries: [^\n]*?: kind: `),
	says("problem.set.lib.audible", `libraries: [^\n]*?: audible: `),
	says("problem.set.lib.inbox", `libraries: [^\n]*?: their folders need different names`),

	says("problem.set.listen", `listen tcp`),
	says("problem.set.type", `(?:line \d+: )?cannot unmarshal `),
}
