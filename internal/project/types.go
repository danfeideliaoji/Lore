// Package project manages bounded local creative documents independently of story facts.
package project

import "errors"

var (
	ErrConflict = errors.New("作品版本或创建请求发生冲突，请重新读取")
	ErrInvalid  = errors.New("作品内容或标识无效")
	ErrFull     = errors.New("作品或备份达到容量上限")
	ErrUnknown  = errors.New("作品写入结果待确认，请重启服务后读取")
	ErrClosed   = errors.New("作品库已关闭")
)

const MaxDocumentBytes = 4 * 1024 * 1024

type Character struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}
type Chapter struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
}
type Fields struct {
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Outline     string      `json:"outline"`
	Characters  []Character `json:"characters"`
	Chapters    []Chapter   `json:"chapters"`
	Skills      []Skill     `json:"skills,omitempty"`
}
type Document struct {
	ID string `json:"id"`
	Fields
	Revision string `json:"revision"`
}
type Info struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
type diskDocument struct {
	Version      int    `json:"version"`
	ID           string `json:"id"`
	InitialTitle string `json:"initial_title"`
	Fields
}
