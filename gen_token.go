package main

import (
	"fmt"
	"gitee.com/flycash/notification-platform/internal/api/grpc/interceptor/jwt"
	gojwt "github.com/golang-jwt/jwt/v4"
)

func main() {
	// 使用配置中的默认 jwt.key "test_key"
	auth := jwt.NewJwtAuth("test_key")
	token, err := auth.Encode(gojwt.MapClaims{
		"biz_id": float64(123),
	})
	if err != nil {
		panic(err)
	}
	fmt.Println("Bearer " + token)
}
