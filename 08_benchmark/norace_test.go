//go:build !race

package benchmark

// raceEnabled はレースディテクタが有効（go test -race）かどうか。ビルドタグで、どちらか一方のファイルだけがコンパイルされる。
const raceEnabled = false
