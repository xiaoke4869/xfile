package search

import (
	"errors"
	"os"
	"strconv"
)

func VerifyHit(hit Hit) error {
	if hit.Volume != "" {
		v, err := volumeID(hit.Path)
		if err != nil {
			return err
		}
		if v != hit.Volume {
			return errors.New("磁盘已变化，无法操作此项目")
		}
	}
	i, err := os.Lstat(hit.Path)
	if err != nil {
		return err
	}
	actual := "file"
	if i.Mode()&os.ModeSymlink != 0 || reparse(i) {
		actual = "link"
	} else if i.IsDir() {
		actual = "directory"
	} else if !i.Mode().IsRegular() {
		return errors.New("不支持此特殊文件类型")
	}
	if actual != hit.Kind {
		return errors.New("文件类型已变化，无法操作此项目")
	}
	want, err := strconv.ParseUint(hit.ObjectID, 10, 64)
	if err != nil || want == 0 {
		return errors.New("此项目身份无法核实，无法操作")
	}
	if want != 0 {
		got, e := pathObjectID(hit.Path, i)
		if e != nil {
			return e
		}
		if got != want {
			return errors.New("文件已被替换，无法操作原项目")
		}
	}
	return nil
}
