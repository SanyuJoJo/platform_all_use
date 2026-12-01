// Package licenseclient 是 License 的产品侧接入 SDK。
//
// 设计目标：业务程序三行接入，且不引入任何国密依赖。
//
//	err := licenseclient.Verify(ctx)                       // 启动时校验一次
//	r.Use(licenseclient.Guard("ssl_proxy"))                // 路由组挂守卫
//	err = licenseclient.CheckServiceQuota(ctx, "ssl_proxy", n) // 服务层查配额
//
// 分层（与项目既有约定一致）：
//   - JSON 规范化、业务判定、状态机：本包（纯 Go）；
//   - SM2-SM3 密码运算：外部 core 二进制 license_core（铜锁实现）。
//
// 本包**不做任何密码运算**，只负责调用 license_core 并解释结果。
// 这样产品进程不需要链接 libcrypto，也就不会引入第二套国密实现。
package licenseclient
