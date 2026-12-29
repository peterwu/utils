package llamactl

const (
	defaultHost         = "127.0.0.1"
	defaultPort         = 9931
	defaultModelsMax    = 0
	defaultMemoryMargin = 1024
	defaultFitTarget    = 1024
	defaultSleepIdle    = 1800
	defaultCtxCap       = 32768
	osFloorMib          = 4096
	agentLabel          = "local.llamactl.router"
	unitName            = "llamactl-router.service"
	startTimeoutSeconds = 30
	globalSection       = "*"
)

var ctxTiers = []int{
	4096, 8192, 16384, 32768, 65536, 131072, 262144, 524288, 1048576,
}

var sidecarPrefixes = []string{"mmproj", "mtp-", "dflash-", "eagle3-"}

var modelEnvVars = map[string]bool{
	"LLAMA_ARG_MODEL":       true,
	"LLAMA_ARG_MODEL_URL":   true,
	"LLAMA_ARG_HF_REPO":     true,
	"LLAMA_ARG_DOCKER_REPO": true,
}
