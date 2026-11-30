//go:build windows

package nexusidentity

type fileOwner struct{}

func detectInheritedOwner(string) (fileOwner, bool) { return fileOwner{}, false }
func applyInheritedOwner(string, fileOwner) error   { return nil }
