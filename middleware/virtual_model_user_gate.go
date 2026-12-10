package middleware

import (
	"net/http"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// RequireUserVirtualModelEnabled 在用户（个人）虚拟模型功能关闭时拦截请求喵。
// 用途：个人虚拟模型的管理接口与「导入到个人」接口；系统级全局虚拟模型的管理与调用不受影响喵。
func RequireUserVirtualModelEnabled() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 喵~防御：开关关闭时统一返回 403，不区分具体接口，也不透露资源是否存在喵。
		if !model.UserVirtualModelFunctionEnabled() {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"code":    "user_virtual_model_disabled",
				"message": "用户虚拟模型功能已关闭",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}
