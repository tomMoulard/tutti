package core

// LocalModel is a model that Tutti can download to the computer of the hub.
type LocalModel struct {
	// ID is its name in the library of Ollama.
	ID, Name, Maker string
	Bytes           int64
}

// LocalModels are the only models that Tutti downloads, the smallest first.
var LocalModels = []LocalModel{
	{"llama3.2:3b", "Llama 3.2 3B", "Meta", 2_000_000_000},
	{"phi4-mini:3.8b", "Phi-4 mini", "Microsoft", 2_500_000_000},
	{"gemma3:4b", "Gemma 3 4B", "Google", 3_300_000_000},
	{"mistral:7b", "Mistral 7B", "Mistral AI", 4_400_000_000},
	{"qwen3:8b", "Qwen3 8B", "Alibaba", 5_200_000_000},
	{"deepseek-r1:8b", "DeepSeek-R1 8B", "DeepSeek", 5_200_000_000},
	{"gpt-oss:20b", "gpt-oss 20B", "OpenAI", 14_000_000_000},
}

// FindLocalModel returns a model of the list.
func FindLocalModel(id string) (LocalModel, bool) {
	for _, m := range LocalModels {
		if m.ID == id {
			return m, true
		}
	}
	return LocalModel{}, false
}

// diskReserve stays free after a download, because the database of the hub is
// possibly on the same disk, and it stops on a full one.
const diskReserve = 2_000_000_000

// FitsDisk tells if a disk with this free space can take a download.
func FitsDisk(bytes, free int64) bool { return free >= bytes+diskReserve }

// DiskIsFull tells if a download must stop, because something else also fills
// the disk.
func DiskIsFull(free int64) bool { return free < diskReserve/2 }
