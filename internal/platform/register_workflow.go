package platform

import workflowhttp "github.com/manish96170/draqen-api/internal/workflow/http"

func init() { // F06, lane C
	register(workflowhttp.Module{})
	register(workflowhttp.LifecycleModule{})
}
