package plan

// Keep a small set of local domains so the initial rules also work before
// the community lists have finished downloading.
var SetupServices = map[string]struct {
	Title, Domains string
	Community      bool
}{
	"youtube":   {"YouTube", "youtube.com youtu.be googlevideo.com ytimg.com youtube-nocookie.com youtubei.googleapis.com", true},
	"telegram":  {"Telegram", "telegram.org t.me telegram.me tdesktop.com", true},
	"discord":   {"Discord", "discord.com discord.gg discordapp.com discordapp.net discord.media", true},
	"netflix":   {"Netflix", "netflix.com netflix.net nflxvideo.net nflximg.net nflxext.com", true},
	"tiktok":    {"TikTok", "tiktok.com tiktokcdn.com tiktokv.com", true},
	"chatgpt":   {"ChatGPT", "chatgpt.com openai.com oaistatic.com oaiusercontent.com", false},
	"claude":    {"Claude", "claude.ai claude.com anthropic.com claudeusercontent.com", false},
	"instagram": {"Instagram", "instagram.com cdninstagram.com instagr.am", false},
}
