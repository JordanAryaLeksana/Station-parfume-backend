package controller

import (
	httperror "backend/src/middlewares/Error"
	"backend/src/modules/order/models"
	"backend/src/modules/order/services"
	paymentservices "backend/src/modules/payment/services"
	"backend/src/utils/response"
	"errors"
	"io"

	"github.com/gin-gonic/gin"
)

func AdminListOrdersHandler(c *gin.Context) {
	var query models.AdminOrderQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		httperror.BadRequestError(c, "invalid query")
		return
	}
	page, err := services.ListAdminOrders(query)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, "Orders retrieved successfully", page)
}

func AdminOrderCountsHandler(c *gin.Context) {
	counts, err := services.CountOrdersByStatus()
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, "Order counts retrieved successfully", counts)
}

func AdminSalesStatsHandler(c *gin.Context) {
	var query models.SalesStatsQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		httperror.BadRequestError(c, "invalid query")
		return
	}
	stats, err := services.SalesStats(query)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, "Sales stats retrieved successfully", stats)
}

func AdminGetOrderHandler(c *gin.Context) {
	order, err := services.FindAdminOrder(c.Param("id"), c.GetString("role"))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, "Order retrieved successfully", order)
}

type staffRun[T any] func(ref string, actorID uint, role string, in *T) (*models.AdminOrder, error)

func runStaffAction[T any](c *gin.Context, bodyOptional bool, run staffRun[T]) (*models.AdminOrder, bool) {
	actorID, ok := currentUser(c)
	if !ok {
		return nil, false
	}
	var input T
	if err := c.ShouldBindJSON(&input); err != nil && !(bodyOptional && errors.Is(err, io.EOF)) {
		httperror.BadRequestError(c, "Invalid request body")
		return nil, false
	}
	order, err := run(c.Param("id"), actorID, c.GetString("role"), &input)
	if err != nil {
		writeError(c, err)
		return nil, false
	}
	return order, true
}

func staffHandler[T any](bodyOptional bool, run staffRun[T]) gin.HandlerFunc {
	return func(c *gin.Context) {
		if order, ok := runStaffAction(c, bodyOptional, run); ok {
			response.OK(c, "Order updated successfully", order)
		}
	}
}

var (
	AdminProcessOrderHandler   = staffHandler(true, services.ProcessOrder)
	AdminShipOrderHandler      = staffHandler(false, services.ShipOrder)
	AdminUpdateShippingHandler = staffHandler(false, services.UpdateShipping)
	AdminReturnOrderHandler    = staffHandler(true, services.ReturnOrder)
	AdminCompleteOrderHandler  = staffHandler(true, services.CompleteOrder)
	AdminChangeDeliveryHandler = staffHandler(false, services.ChangeToPickup)
	AdminRefundOrderHandler    = staffHandler(false, services.RefundOrder)
)

func AdminCancelOrderHandler(c *gin.Context) {
	order, ok := runStaffAction(c, false, services.StaffCancelOrder)
	if !ok {
		return
	}
	paymentservices.CancelOrderSessions(c.Request.Context(), order.ID)
	if fresh, err := services.FindAdminOrder(order.OrderNo, c.GetString("role")); err == nil {
		order = fresh
	}
	response.OK(c, "Order updated successfully", order)
}
