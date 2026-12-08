package license_server

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRegisterAdminCRLRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewHandler(NewService(setupDB(t), &fakeSigner{}), "")
	g := r.Group("/license-center")
	defer func() {
		if v := recover(); v != nil {
			t.Fatalf("register routes panic: %v", v)
		}
	}()
	h.RegisterAdmin(g)
}
