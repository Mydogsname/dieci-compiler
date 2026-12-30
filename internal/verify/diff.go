package verify

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

type FileChange struct {
	OldPath      string `json:"oldPath,omitempty"`
	Path         string `json:"path,omitempty"`
	NewLines     []int  `json:"newLines,omitempty"`
	DeletedLines []int  `json:"deletedLines,omitempty"`
}

func runGit(root string, args ...string) (string, error) {
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return "", fmt.Errorf("git %s：%s", strings.Join(args, " "), message)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func resolveCommit(root, ref string) (string, error) {
	if strings.TrimSpace(ref) == "" {
		return "", errors.New("--base 不能为空")
	}
	commit, err := runGit(root, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("基线不是有效提交 %s：%w", ref, err)
	}
	return strings.TrimSpace(commit), nil
}

func requireRepoRoot(root string) error {
	top, err := runGit(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("当前目录不是 Git 仓库：%w", err)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absTop, err := filepath.Abs(top)
	if err != nil {
		return err
	}
	if filepath.Clean(absRoot) != filepath.Clean(absTop) {
		return fmt.Errorf("dieci verify 必须在 Git 仓库根目录运行：工作目录 %s，仓库根目录 %s", absRoot, absTop)
	}
	return nil
}

// ChangedFiles 比较基线提交和当前 HEAD，返回新增、修改和删除的代码行。
func ChangedFiles(root, base string) ([]FileChange, error) {
	if err := requireRepoRoot(root); err != nil {
		return nil, err
	}
	commit, err := resolveCommit(root, base)
	if err != nil {
		return nil, err
	}
	output, err := runGit(root, "diff", "--unified=0", "--no-color", "--no-ext-diff", "--no-renames", "--no-prefix", commit+"...HEAD", "--")
	if err != nil {
		return nil, err
	}
	if output == "" {
		return []FileChange{}, nil
	}
	return parseDiff(output)
}

func parseDiff(diff string) ([]FileChange, error) {
	changes := make(map[string]*FileChange)
	var current *FileChange
	var oldPath string
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			current = nil
			oldPath = ""
			continue
		}
		if strings.HasPrefix(line, "--- ") {
			path, err := parseDiffPath(strings.TrimPrefix(line, "--- "))
			if err != nil {
				return nil, err
			}
			oldPath = path
			continue
		}
		if strings.HasPrefix(line, "+++ ") {
			newPath, err := parseDiffPath(strings.TrimPrefix(line, "+++ "))
			if err != nil {
				return nil, err
			}
			key := oldPath + "\x00" + newPath
			if existing, ok := changes[key]; ok {
				current = existing
			} else {
				current = &FileChange{OldPath: oldPath, Path: newPath}
				changes[key] = current
			}
			oldPath = ""
			continue
		}
		if current == nil {
			continue
		}
		match := hunkHeader.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		oldStart, _ := strconv.Atoi(match[1])
		oldCount := 1
		if match[2] != "" {
			oldCount, _ = strconv.Atoi(match[2])
		}
		newStart, _ := strconv.Atoi(match[3])
		newCount := 1
		if match[4] != "" {
			newCount, _ = strconv.Atoi(match[4])
		}
		for lineNumber := oldStart; lineNumber < oldStart+oldCount; lineNumber++ {
			current.DeletedLines = append(current.DeletedLines, lineNumber)
		}
		for lineNumber := newStart; lineNumber < newStart+newCount; lineNumber++ {
			current.NewLines = append(current.NewLines, lineNumber)
		}
	}
	result := make([]FileChange, 0, len(changes))
	for _, change := range changes {
		if len(change.NewLines) == 0 && len(change.DeletedLines) == 0 {
			continue
		}
		change.NewLines = uniqueSorted(change.NewLines)
		change.DeletedLines = uniqueSorted(change.DeletedLines)
		result = append(result, *change)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Path != result[j].Path {
			return result[i].Path < result[j].Path
		}
		return result[i].OldPath < result[j].OldPath
	})
	return result, nil
}

func parseDiffPath(raw string) (string, error) {
	raw = strings.TrimSuffix(strings.TrimSpace(raw), "\t")
	if raw == "/dev/null" {
		return "", nil
	}
	if strings.HasPrefix(raw, `"`) {
		unquoted, err := strconv.Unquote(raw)
		if err != nil {
			return "", fmt.Errorf("无法解析 diff 路径：%s", raw)
		}
		raw = unquoted
	}
	return raw, nil
}

func uniqueSorted(values []int) []int {
	if len(values) == 0 {
		return nil
	}
	sort.Ints(values)
	out := values[:1]
	for _, value := range values[1:] {
		if value != out[len(out)-1] {
			out = append(out, value)
		}
	}
	return out
}
