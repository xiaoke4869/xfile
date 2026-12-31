package main

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strconv"
	"xfile/internal/core"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type FeatureContext struct {
	Platform       string        `json:"platform"`
	Kind           string        `json:"kind"`
	Name           string        `json:"name"`
	Sources        []core.Source `json:"sources"`
	Directory      string        `json:"directory"`
	OtherDirectory string        `json:"otherDirectory"`
	RecoveryID     string        `json:"recoveryId"`
}

var featureTitles = map[string]string{
	"search": "全局搜索", "large": "查找大文件",
	"archive": "按属性归档", "compare": "双目录对比与合并", "directories": "从文本创建目录",
	"merge": "归并目录", "extract": "递归提取文件", "structure": "导出目录结构",
}

func callerWindow(ctx context.Context) application.Window {
	if ctx == nil {
		return nil
	}
	window, _ := ctx.Value(application.WindowKey).(application.Window)
	return window
}

func callerName(ctx context.Context) string {
	if window := callerWindow(ctx); window != nil {
		return window.Name()
	}
	return ""
}

func (state *mergePreviewState) invalidate() {
	if state.previewCancel != nil {
		state.previewCancel()
		state.previewCancel = nil
	}
	state.plan = nil
	state.scan = nil
	state.targetEntries = nil
	state.scanKey, state.targetKey = "", ""
}

// Caller holds mu. Legacy in-process callers retain their original default session.
func (s *FileService) mergePreviewLocked(session string) *mergePreviewState {
	if session == "" {
		return &s.mergePreviewState
	}
	if s.mergePreviews == nil {
		s.mergePreviews = make(map[string]*mergePreviewState)
	}
	if s.mergePreviews[session] == nil {
		s.mergePreviews[session] = &mergePreviewState{}
	}
	return s.mergePreviews[session]
}

func (s *FileService) mergeWindow(ctx context.Context) (string, error) {
	name := callerName(ctx)
	if name != "feature-merge" && name != "feature-extract" {
		return "", errors.New("无效的归并或提取窗口")
	}
	return name + ":" + strconv.FormatUint(uint64(callerWindow(ctx).ID()), 10), nil
}

func (s *FileService) WindowPreview(ctx context.Context, config core.Config, revision int, refresh bool) (PreviewResult, error) {
	name, err := s.mergeWindow(ctx)
	if err != nil {
		return PreviewResult{}, err
	}
	if callerName(ctx) == "feature-extract" {
		config.Mode = "extract"
	} else if config.Mode == "extract" {
		return PreviewResult{}, errors.New("请在提取窗口预览此任务")
	}
	if callerName(ctx) == "feature-extract" && len(config.Sources) != 1 {
		return PreviewResult{}, errors.New("递归提取请选择一个来源目录")
	}
	paths := []string{}
	for _, source := range config.Sources {
		paths = append(paths, source.Path)
	}
	if err := s.validateExistingDirectories(paths...); err != nil {
		return PreviewResult{}, err
	}
	if _, err := s.ValidateTargetDirectory(config.Target); err != nil {
		return PreviewResult{}, err
	}
	return s.preview(name, config, revision, refresh)
}
func (s *FileService) WindowPlanPage(ctx context.Context, id string, offset int, existing bool) (any, error) {
	name, err := s.mergeWindow(ctx)
	if err != nil {
		return nil, err
	}
	return s.planPage(name, id, offset, existing)
}
func (s *FileService) WindowStart(ctx context.Context, id string, revision int) (string, error) {
	name, err := s.mergeWindow(ctx)
	if err != nil {
		return "", err
	}
	done, err := s.windowJob(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	s.mu.Lock()
	plan := s.mergePreviewLocked(name).plan
	var paths []string
	if plan != nil {
		for _, source := range plan.Config.Sources {
			paths = append(paths, source.Path)
		}
	}
	s.mu.Unlock()
	if err := s.validateExistingDirectories(paths...); err != nil {
		return "", err
	}
	if plan != nil {
		if _, err := s.ValidateTargetDirectory(plan.Config.Target); err != nil {
			return "", err
		}
	}
	id, err = s.start(name, id, revision)
	if err == nil {
		s.ownWindowTask(callerName(ctx), id)
	}
	return id, err
}
func (s *FileService) WindowPrepareRecovery(ctx context.Context, id string, revision int) (PreviewResult, error) {
	name, err := s.mergeWindow(ctx)
	if err != nil {
		return PreviewResult{}, err
	}
	return s.prepareRecovery(name, id, revision)
}
func (s *FileService) WindowStartArchive(ctx context.Context, config core.ArchiveConfig, id string) (core.Task, error) {
	done, err := s.windowJob(ctx)
	if err != nil {
		return core.Task{}, err
	}
	defer done()
	if err := s.validateExistingDirectories(config.Source); err != nil {
		return core.Task{}, err
	}
	if _, err := s.ValidateTargetDirectory(config.Target); err != nil {
		return core.Task{}, err
	}
	task, err := s.StartArchive(config, id)
	if err == nil {
		s.ownWindowTask(callerName(ctx), task.ID)
	}
	return task, err
}
func (s *FileService) WindowStartCompare(ctx context.Context, id string, revision int64) (core.Task, error) {
	done, err := s.windowJob(ctx)
	if err != nil {
		return core.Task{}, err
	}
	defer done()
	task, err := s.StartCompare(id, revision)
	if err == nil {
		s.ownWindowTask(callerName(ctx), task.ID)
	}
	return task, err
}
func (s *FileService) WindowCreateTextDirectories(ctx context.Context, directory, text, format, id string) (core.OperationResult, error) {
	done, err := s.windowJob(ctx)
	if err != nil {
		return core.OperationResult{}, err
	}
	defer done()
	return s.CreateTextDirectories(directory, text, format, id)
}
func (s *FileService) WindowExportDirectoryText(ctx context.Context, source string, hidden bool, options core.DirectoryExportOptions) (string, error) {
	done, err := s.windowJob(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	return s.exportDirectory(callerWindow(ctx), source, hidden, false, options)
}
func (s *FileService) WindowExportDirectoryCSV(ctx context.Context, source string, hidden bool, options core.DirectoryExportOptions) (string, error) {
	done, err := s.windowJob(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	return s.exportDirectory(callerWindow(ctx), source, hidden, true, options)
}
func (s *FileService) WindowExportReports(ctx context.Context, id string) (string, error) {
	done, err := s.windowJob(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	return s.exportReports(callerWindow(ctx), id)
}
func (s *FileService) WindowSaveArchiveTypeRules(ctx context.Context, rules core.ArchiveTypeRules) (core.ArchiveTypeRules, error) {
	done, err := s.windowJob(ctx)
	if err != nil {
		return core.ArchiveTypeRules{}, err
	}
	defer done()
	return s.SaveArchiveTypeRules(rules)
}

// Read a merge task by identity, even if another window has since started work.
func (s *FileService) WindowMergeTask(id string) (core.Task, error) {
	s.mu.Lock()
	if s.task.ID == id {
		task := s.task
		task.States = nil
		s.mu.Unlock()
		return task, nil
	}
	s.mu.Unlock()
	return s.readTask(id)
}

func (s *FileService) chooseDirectory(window application.Window) (string, error) {
	return s.app.Dialog.OpenFile().AttachToWindow(window).SetTitle("选择目录").CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(false).PromptForSingleSelection()
}

// Track synchronous work as well as asynchronous tasks so native close controls
// cannot dispose a window between accepting a write and returning its task ID.
func (s *FileService) windowJob(ctx context.Context) (func(), error) {
	name := callerName(ctx)
	s.mu.Lock()
	window := callerWindow(ctx)
	id, exists := s.windowIDs[name]
	if window == nil || !exists || id != window.ID() {
		s.mu.Unlock()
		return nil, errors.New("窗口已关闭，请重新打开功能")
	}
	if s.windowJobs == nil {
		s.windowJobs = make(map[string]int)
	}
	s.windowJobs[name]++
	s.mu.Unlock()
	return func() { s.mu.Lock(); s.windowJobs[name]--; s.mu.Unlock(); s.stateChanged() }, nil
}
func (s *FileService) ownWindowTask(name, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.windowTasks == nil {
		s.windowTasks = make(map[string]string)
	}
	s.windowTasks[name] = id
}

func (s *FileService) WindowCancel(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" || !(s.taskRunning && s.task.ID == id || s.fileOperationRunning && s.fileOperationID == id) {
		return errors.New("该任务已结束，请刷新任务状态")
	}
	if s.taskCancel != nil {
		s.taskCancel()
	}
	return nil
}

type WindowState struct {
	Running      bool      `json:"running"`
	Task         core.Task `json:"task"`
	FilesVersion uint64    `json:"filesVersion"`
	LogsVersion  uint64    `json:"logsVersion"`
}

func (s *FileService) WindowState() WindowState {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := s.task
	if s.fileOperationRunning || !s.taskRunning && s.fileTask.Started.After(task.Started) {
		task = s.fileTask
	}
	// Keep broadcasts and polling bounded; detail endpoints retain full results.
	task.States, task.Items = nil, nil
	if s.taskRunning || s.fileOperationRunning {
		task.Status = "running"
	}
	return WindowState{Running: s.taskRunning || s.fileOperationRunning, Task: task, FilesVersion: s.filesVersion, LogsVersion: s.logsVersion}
}
func (s *FileService) stateChanged() {
	if s.app != nil {
		s.app.Event.Emit("xfile:state-changed")
	}
}
func (s *FileService) Theme(fallback string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.theme == "" {
		s.theme = validTheme(fallback)
	}
	return s.theme
}
func validTheme(value string) string {
	if value == "light" || value == "dark" {
		return value
	}
	return "system"
}
func (s *FileService) SetTheme(value string) {
	value = validTheme(value)
	s.mu.Lock()
	s.theme = value
	s.mu.Unlock()
	if s.app != nil {
		s.app.Event.Emit("xfile:theme", value)
	}
}

func (s *FileService) OpenFeature(kind string, initial FeatureContext) error {
	title, ok := featureTitles[kind]
	if !ok {
		return errors.New("未知功能")
	}
	if s.app == nil {
		return errors.New("窗口服务尚未就绪")
	}
	s.windowMu.Lock()
	defer s.windowMu.Unlock()
	name := "feature-" + kind
	if window, exists := s.app.Window.GetByName(name); exists {
		window.Show()
		window.Focus()
		return nil
	}
	initial.Kind, initial.Name, initial.Platform = kind, name, runtime.GOOS
	s.mu.Lock()
	if s.featureContexts == nil {
		s.featureContexts = make(map[string]FeatureContext)
	}
	s.featureContexts[name] = initial
	s.mu.Unlock()
	window := s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: name, Title: title + " — XFile", Width: 1120, Height: 780, MinWidth: 1000, MinHeight: 680, URL: "/?feature=" + kind,
		Mac: application.MacWindow{TitleBar: application.MacTitleBarHiddenInset, Backdrop: application.MacBackdropNormal, Appearance: application.DefaultAppearance},
	})
	s.configureWindow(window)
	return nil
}
func (s *FileService) FeatureWindowContext(ctx context.Context) (FeatureContext, error) {
	name := callerName(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	initial, ok := s.featureContexts[name]
	if !ok {
		return FeatureContext{}, errors.New("功能窗口上下文已失效，请重新打开")
	}
	return initial, nil
}
func (s *FileService) ShowMainWindow() {
	if s.app == nil {
		return
	}
	s.windowMu.Lock()
	defer s.windowMu.Unlock()
	if window, exists := s.app.Window.GetByName("main"); exists {
		window.Show()
		window.Focus()
		return
	}
	s.newMainWindow()
}
func (s *FileService) newMainWindow() *application.WebviewWindow {
	window := s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "main", Title: "XFile", Width: 1360, Height: 880, MinWidth: 1000, MinHeight: 680, URL: "/", EnableFileDrop: true,
		Mac: application.MacWindow{TitleBar: application.MacTitleBarHiddenInset, Backdrop: application.MacBackdropNormal, Appearance: application.DefaultAppearance},
	})
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		target := event.Context().DropTargetDetails()
		if target != nil && target.ElementID == "sidebar-favorites" && target.Attributes["data-file-drop-target"] == "favorites" {
			s.app.Event.Emit("xfile:favorite-drop", event.Context().DroppedFiles())
		}
	})
	s.configureWindow(window)
	return window
}

// Caller holds mu.
func (s *FileService) canCloseLocked(name string, last bool) bool {
	if s.windowJobs[name] > 0 {
		return false
	}
	active := s.taskRunning || s.fileOperationRunning
	if !active {
		return true
	}
	if last {
		return false
	}
	id := s.task.ID
	if s.fileOperationRunning {
		id = s.fileOperationID
	}
	if s.windowTasks[name] == id && id != "" {
		return false
	}
	// Existing browser file operations belong to main. Feature starts are protected
	// by windowJobs until their asynchronous task has an owner.
	if name == "main" {
		for owner, task := range s.windowTasks {
			if owner != "main" && task == id && id != "" {
				return true
			}
		}
		for owner, count := range s.windowJobs {
			if owner != "main" && count > 0 {
				return true
			}
		}
		return false
	}
	return true
}
func (s *FileService) notifyCloseBlocked(name string) {
	s.app.Event.Emit("xfile:close-blocked", name)
}
func (s *FileService) configureWindow(window *application.WebviewWindow) {
	configureWindowRendering(window)
	name := window.Name()
	s.mu.Lock()
	if s.windowIDs == nil {
		s.windowIDs = make(map[string]uint)
	}
	s.windowIDs[name] = window.ID()
	s.mu.Unlock()
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		s.mu.Lock()
		allowed := s.canCloseLocked(name, len(s.app.Window.GetAll()) <= 1)
		if !allowed {
			s.mu.Unlock()
			event.Cancel()
			s.notifyCloseBlocked(name)
			return
		}
		defer s.mu.Unlock()
		delete(s.windowIDs, name)
		session := name + ":" + strconv.FormatUint(uint64(window.ID()), 10)
		if state := s.mergePreviews[session]; state != nil {
			state.invalidate()
			delete(s.mergePreviews, session)
		}
		delete(s.featureContexts, name)
		delete(s.windowTasks, name)
		delete(s.windowJobs, name)
		if name == "feature-search" || name == "feature-large" {
			s.closeSearchOwner(session)
		}
		if name == "feature-compare" {
			if s.comparePreviewCancel != nil {
				s.comparePreviewCancel()
			}
			s.comparePreviewCancel = nil
			s.comparePlan = nil
			s.compareRevision++
		}
		if name == "feature-archive" {
			if s.archivePreviewCancel != nil {
				s.archivePreviewCancel()
			}
			s.archivePreviewCancel = nil
			s.archivePreviewRevision++
		}
	})
}

func (s *FileService) shouldQuit() bool {
	s.mu.Lock()
	busy := s.taskRunning || s.fileOperationRunning
	for _, count := range s.windowJobs {
		busy = busy || count > 0
	}
	s.mu.Unlock()
	if busy {
		for _, window := range s.app.Window.GetAll() {
			s.notifyCloseBlocked(window.Name())
		}
	}
	return !busy
}

// An explicit recovery action opens the matching feature and applies its plan.
func (s *FileService) OpenRecovery(id string) error {
	task, err := s.readTask(id)
	if err != nil {
		return err
	}
	if task.Operation != "" {
		return errors.New("此任务不支持归并恢复")
	}
	kind := "merge"
	// Read the recorded plan without recalculating or changing the filesystem.
	plan, err := core.RecoveryPlan(context.Background(), filepath.Join(s.tasksPath, id))
	if err != nil {
		return err
	}
	if plan.Config.Mode == "extract" {
		kind = "extract"
	}
	name := "feature-" + kind
	if window, exists := s.app.Window.GetByName(name); exists {
		// An explicit recovery action is distinct from merely opening a menu item.
		s.app.Event.Emit("xfile:recovery-request", map[string]string{"window": name, "id": id})
		window.Show()
		window.Focus()
		return nil
	}
	return s.OpenFeature(kind, FeatureContext{RecoveryID: id, Directory: plan.Config.Target})
}
