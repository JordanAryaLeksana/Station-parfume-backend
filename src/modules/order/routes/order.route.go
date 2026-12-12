package routes

import (
	authMiddleware "backend/src/middlewares/AuthMiddlewares"
	"backend/src/modules/order/controller"
	"backend/src/repository"
	"github.com/gin-gonic/gin"
	"os"
)

// RegisterOrderRoutes: order milik user di token; /admin/orders khusus staf.
// Aman didaftarkan karena middleware auth/role sekarang memanggil Abort.
func RegisterOrderRoutes(rg *gin.RouterGroup) {
	rg.GET("/shipping/options", controller.ShippingOptionsHandler)

	orderGroup := rg.Group("/orders", authMiddleware.AuthMiddleware(os.Getenv("JWT_SECRET")))
	{
		orderGroup.POST("", controller.CheckoutHandler) // checkout dari keranjang
		orderGroup.GET("", controller.GetMyOrdersHandler)
		orderGroup.GET("/:id", controller.GetOrderByIDHandler)
		orderGroup.PUT("/:id/cancel", controller.CancelOrderHandler)
	}

	admin := rg.Group("/admin/orders", authMiddleware.AuthMiddleware(os.Getenv("JWT_SECRET")), authMiddleware.RoleBasedAccess(repository.StaffRoles...))
	{
		admin.GET("", controller.AdminListOrdersHandler)
		admin.GET("/counts", controller.AdminOrderCountsHandler)
		admin.GET("/:id", controller.AdminGetOrderHandler)
		admin.POST("/:id/process", controller.AdminProcessOrderHandler)
		admin.POST("/:id/ship", controller.AdminShipOrderHandler)
		admin.PATCH("/:id/shipping", controller.AdminUpdateShippingHandler)
		admin.POST("/:id/return", controller.AdminReturnOrderHandler)
		admin.POST("/:id/complete", controller.AdminCompleteOrderHandler)
		admin.POST("/:id/cancel", controller.AdminCancelOrderHandler)
		admin.PATCH("/:id/delivery", controller.AdminChangeDeliveryHandler)
		admin.POST("/:id/refund", controller.AdminRefundOrderHandler)
	}

	stats := rg.Group("/admin/stats", authMiddleware.AuthMiddleware(os.Getenv("JWT_SECRET")), authMiddleware.RoleBasedAccess(repository.RoleOwner, repository.RoleAdmin))
	{
		stats.GET("/sales", controller.AdminSalesStatsHandler)
	}
}
