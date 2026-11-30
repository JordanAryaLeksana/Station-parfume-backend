package controller

import (
	httperror "backend/src/middlewares/Error"
	"backend/src/modules/order/models"
	"backend/src/modules/order/services"
	"backend/src/utils/response"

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

func AdminGetOrderHandler(c *gin.Context) {
	order, err := services.FindAdminOrder(c.Param("id"), c.GetString("role"))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, "Order retrieved successfully", order)
}
