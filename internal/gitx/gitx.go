package gitx

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

type FileFact struct {
	Path          string
	ContentSHA256 string
	ByteLen       int
	LineCount     *int
	Binary        bool
}

type commandError struct {
	args   []string
	stderr string
	err    error
}

func (e *commandError) Error() string {
	detail := strings.TrimSpace(e.stderr)
	if detail == "" {
		detail = e.err.Error()
	}
	return fmt.Sprintf("git %s 失败：%s", strings.Join(e.args, " "), detail)
}

func git(root string, args ...string) ([]byte, int, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
		if exitCode == 0 {
			return nil, -1, fmt.Errorf("执行 git 失败：%w", err)
		}
		return stdout.Bytes(), exitCode, &commandError{args: args, stderr: stderr.String(), err: err}
	}
	return stdout.Bytes(), 0, nil
}

func normalizeForCompare(value string) string {
	value = filepath.Clean(value)
	if runtime.GOOS == "windows" {
		value = strings.ToLower(value)
	}
	return value
}

// RepoRoot 要求当前工作区就是 Git 仓库根目录，避免 .dieci 与仓库相对路径错位。
func RepoRoot(root string) error {
	output, _, err := git(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return errors.New("当前工作区不是 Git 仓库")
	}
	top := strings.TrimSpace(string(output))
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	realTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		return err
	}
	absRoot, err := filepath.Abs(realRoot)
	if err != nil {
		return err
	}
	absTop, err := filepath.Abs(realTop)
	if err != nil {
		return err
	}
	if normalizeForCompare(absRoot) != normalizeForCompare(absTop) {
		return fmt.Errorf("必须在 Git 仓库根目录执行：仓库根 %s，当前工作区 %s", absTop, absRoot)
	}
	return nil
}

func Head(root string) (string, error) {
	if err := RepoRoot(root); err != nil {
		return "", err
	}
	output, _, err := git(root, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", errors.New("当前仓库还没有提交，请先创建代码提交")
	}
	return strings.TrimSpace(string(output)), nil
}

func NormalizePath(raw string) (string, error) {
	path := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if path == "" {
		return "", errors.New("文件路径不能为空")
	}
	if strings.HasPrefix(path, "/") || (len(path) >= 2 && path[1] == ':' && path[0] != 0) {
		return "", fmt.Errorf("必须使用仓库相对路径：%s", raw)
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("文件路径含控制字符：%s", raw)
		}
	}
	for strings.HasPrefix(path, "./") {
		path = strings.TrimPrefix(path, "./")
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("文件路径不合法：%s", raw)
		}
	}
	return strings.Join(parts, "/"), nil
}

func CheckCommittedFile(root, head, rawPath string) (FileFact, error) {
	path, err := NormalizePath(rawPath)
	if err != nil {
		return FileFact{}, err
	}
	if _, _, err := git(root, "ls-files", "--error-unmatch", "--", path); err != nil {
		return FileFact{}, fmt.Errorf("%s 不是 Git 已跟踪文件", path)
	}
	if _, exitCode, err := git(root, "diff", "--quiet", "HEAD", "--", path); err != nil {
		if exitCode == 1 {
			return FileFact{}, fmt.Errorf("%s 有未提交改动，请先 git add 并提交，再收集代码", path)
		}
		return FileFact{}, err
	}
	blob, _, err := git(root, "cat-file", "blob", head+":"+path)
	if err != nil {
		return FileFact{}, fmt.Errorf("%s 在当前提交中不存在或不是文件", path)
	}
	hash := sha256.Sum256(blob)
	fact := FileFact{
		Path:          path,
		ContentSHA256: hex.EncodeToString(hash[:]),
		ByteLen:       len(blob),
	}
	if bytes.IndexByte(blob, 0) >= 0 || !utf8.Valid(blob) {
		fact.Binary = true
		return fact, nil
	}
	lines := 0
	if len(blob) > 0 {
		lines = bytes.Count(blob, []byte("\n"))
		if blob[len(blob)-1] != '\n' {
			lines++
		}
	}
	fact.LineCount = &lines
	return fact, nil
}
