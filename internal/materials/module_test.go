package materials

import (
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

func TestRouteContract(t *testing.T) {
	fragment, err := routesapi.ParseFragment(spec)
	check(t, err)
	if len(fragment.Paths()) != 5 {
		t.Fatal(fragment.Paths())
	}
}
