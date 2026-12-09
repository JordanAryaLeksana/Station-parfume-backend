package controller

import (
	httperror "backend/src/middlewares/Error"
	"backend/src/modules/user/models"
	"backend/src/modules/user/services"
	"backend/src/utils/response"
	"errors"
	"log"

	"github.com/gin-gonic/gin"
)

// writeError memetakan error service ke status HTTP.
func writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrForbidden):
		httperror.ForbiddenError(c, err.Error())
	case errors.Is(err, services.ErrNotFound):
		httperror.NotFoundError(c, "User not found")
	case errors.Is(err, services.ErrValidation):
		httperror.BadRequestError(c, err.Error())
	case errors.Is(err, services.ErrConflict):
		httperror.ConflictError(c, services.ErrConflict.Error())
	case errors.Is(err, services.ErrUnavailable):
		log.Printf("users: %v", err)
		httperror.ServiceUnavailableError(c, "Layanan autentikasi sedang bermasalah, coba lagi")
	default:
		log.Printf("users: %v", err)
		httperror.InternalServerError(c, "Internal server error")
	}
}

func CreateUser(c *gin.Context) {
	var input models.UserDTORequest
	if err := c.ShouldBindJSON(&input); err != nil {
		httperror.BadRequestError(c, "Invalid input data")
		return
	}

	userResponse, err := services.CreateUser(c.GetString("role"), &input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.Created(c, "User Created", userResponse)
}

func GetAllUsers(c *gin.Context) {
	var query models.UserQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		httperror.BadRequestError(c, "invalid query")
		return
	}
	users, err := services.ListUsers(c.GetString("role"), query)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, "Users Retrieved", users)
}

func GetUserById(c *gin.Context) {
	user, err := services.GetUserById(c.GetString("role"), c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, "User Retrieved", user)
}

func UpdateUser(c *gin.Context) {
	id := c.Param("id")
	var input models.UserDTORequest
	if err := c.ShouldBindJSON(&input); err != nil {
		httperror.BadRequestError(c, "Invalid input data")
		return
	}

	userResponse, err := services.UpdateUser(c.GetString("role"), id, &input)
	if err != nil {
		writeError(c, err)
		return
	}

	response.OK(c, "User Updated", userResponse)
}

func SetPassword(c *gin.Context) {
	var input models.PasswordRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		httperror.BadRequestError(c, "Invalid input data")
		return
	}
	if err := services.SetPassword(c.GetString("role"), c.Param("id"), &input); err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, "Password Updated", nil)
}

func DeleteUser(c *gin.Context) {
	id := c.Param("id")
	if err := services.DeleteUser(c.GetString("role"), id); err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, "User Deleted", nil)
}
