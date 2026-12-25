//go:build !unix

package store

// 非 unix 系统没有 flock，请避免让多个进程共用同一个数据目录。
func lock(string) (func(), error) {
	return func() {}, nil
}
