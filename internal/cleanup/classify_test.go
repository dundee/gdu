package cleanup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
)

const home = "/home/u"

// node describes a test tree: a file when children is nil, a directory
// otherwise. A directory's usage is the sum of its children.
type node struct {
	name     string
	usage    int64
	children []node
}

func dir(name string, children ...node) node { return node{name: name, children: children} }
func file(name string, usage int64) node     { return node{name: name, usage: usage} }

// build creates an in-memory tree rooted at basePath/root.name.
func build(basePath string, root node) *analyze.Dir {
	d := &analyze.Dir{File: &analyze.File{Name: root.name}, BasePath: basePath}
	fill(d, root.children)
	return d
}

func fill(d *analyze.Dir, children []node) {
	for _, c := range children {
		var item fs.Item
		if c.children != nil {
			sub := &analyze.Dir{File: &analyze.File{Name: c.name, Parent: d}}
			fill(sub, c.children)
			item = sub
		} else {
			item = &analyze.File{Name: c.name, Usage: c.usage, Size: c.usage, Parent: d}
		}
		d.Files = append(d.Files, item)
		d.Usage += item.GetUsage()
		d.Size += item.GetSize()
	}
}

func child(t *testing.T, it fs.Item, names ...string) fs.Item {
	t.Helper()
	for _, name := range names {
		var found fs.Item
		for c := range it.GetFiles(fs.SortByName, fs.SortAsc) {
			if c.GetName() == name {
				found = c
			}
		}
		require.NotNil(t, found, "child %q of %s", name, it.GetPath())
		it = found
	}
	return it
}

func newClassifier(t *testing.T, cfg Config) *Classifier {
	t.Helper()
	c, err := NewClassifier(cfg, home)
	require.NoError(t, err)
	return c
}

func TestMarkerRequired(t *testing.T) {
	root := build("/home", dir("u",
		dir("app", file("package.json", 1), dir("node_modules", file("x.js", 100))),
		dir("loose", dir("node_modules", file("y.js", 50))),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	m, ok := res.Match(child(t, root, "app", "node_modules"))
	require.True(t, ok)
	assert.Equal(t, BuildArtifact, m.Category)
	assert.Equal(t, Safe, m.Confidence)

	_, ok = res.Match(child(t, root, "loose", "node_modules"))
	assert.False(t, ok, "node_modules without package.json is not a candidate")
}

func TestUnitMatchIsInheritedByDescendants(t *testing.T) {
	root := build("/home", dir("u",
		dir("app", file("package.json", 1), dir("node_modules", dir("pkg", file("model.gguf", 10)))),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	// the model inside node_modules is part of the build artifact, not a
	// model of its own, and is not counted twice
	inner := child(t, root, "app", "node_modules", "pkg", "model.gguf")
	m, ok := res.Match(inner)
	require.True(t, ok)
	assert.Equal(t, Match{Category: BuildArtifact, Confidence: Safe, Hint: m.Hint, Inherited: true}, m)
	assert.Equal(t, Totals{BuildArtifact: {Usage: 10, Size: 10}}, res.Totals(inner))
	assert.Equal(t, Totals{BuildArtifact: {Usage: 10, Size: 10}}, res.Totals(child(t, root, "app")))

	own, ok := res.Match(child(t, root, "app", "node_modules"))
	require.True(t, ok)
	assert.False(t, own.Inherited)

	_, ok = res.Match(child(t, root, "app", "package.json"))
	assert.False(t, ok)
}

func TestPathRulesAndPrecedence(t *testing.T) {
	root := build("/home", dir("u",
		dir(".cache", dir("huggingface", file("w", 30)), dir("thumbs", file("t", 5))),
		dir("Downloads", file("a.zip", 7), file("setup.dmg", 9)),
		dir("src", file("b.zip", 3)),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	tests := []struct {
		path     []string
		category Category
		matched  bool
	}{
		{[]string{".cache", "huggingface"}, MLModel, true},
		{[]string{".cache", "thumbs"}, AppCache, true},
		{[]string{"Downloads", "a.zip"}, Installer, true},
		{[]string{"Downloads", "setup.dmg"}, Installer, true},
		{[]string{"src", "b.zip"}, "", false},
	}
	for _, tt := range tests {
		m, ok := res.Match(child(t, root, tt.path...))
		assert.Equal(t, tt.matched, ok, tt.path)
		assert.Equal(t, tt.category, m.Category, tt.path)
	}
	_, ok := res.Match(child(t, root, ".cache"))
	assert.False(t, ok, "~/.cache itself is not a unit, its children are")
}

func TestTotalsAggregateMixedDirectory(t *testing.T) {
	root := build("/home", dir("u",
		dir("p", file("package.json", 1), dir("node_modules", file("x", 100)), file("notes.txt", 20)),
		dir("m", file("a.gguf", 40), file("b.safetensors", 60)),
		file("doc.txt", 5),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	assert.Equal(t, Totals{
		BuildArtifact: {Usage: 100, Size: 100},
		MLModel:       {Usage: 100, Size: 100},
	}, res.Totals(root))
	assert.Equal(t, Totals{MLModel: {Usage: 40, Size: 40}}, res.Totals(child(t, root, "m", "a.gguf")))
	assert.Nil(t, res.Totals(child(t, root, "doc.txt")))
}

func TestExclusionsAndUserRules(t *testing.T) {
	root := build("/home", dir("u",
		dir("work", file("package.json", 1), dir("node_modules", file("x", 100))),
		dir("data", dir("weights", file("w", 10))),
	))
	res := newClassifier(t, Config{
		Exclude: []string{"~/work"},
		Rules:   []Rule{{Category: MLModel, Dir: "weights", Hint: "mine"}},
	}).Analyze(root, nil)

	_, ok := res.Match(child(t, root, "work", "node_modules"))
	assert.False(t, ok)

	m, ok := res.Match(child(t, root, "data", "weights"))
	require.True(t, ok)
	assert.Equal(t, Match{Category: MLModel, Confidence: Review, Hint: "mine"}, m)
}

func TestInvalidRules(t *testing.T) {
	tests := map[string]Rule{
		"unknown category":   {Category: "junk", Dir: "x"},
		"unknown confidence": {Category: MLModel, Confidence: "maybe", Dir: "x"},
		"no matcher":         {Category: MLModel},
		"two matchers":       {Category: MLModel, Dir: "x", File: "y"},
		"bad glob":           {Category: MLModel, File: "["},
	}
	for name, rule := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := NewClassifier(Config{Rules: []Rule{rule}}, home)
			assert.Error(t, err)
		})
	}
}

func TestVirtualRootChildrenUseOwnPaths(t *testing.T) {
	a := build("/home/u", dir("a", file("package.json", 1), dir("node_modules", file("x", 4))))
	b := build("/home/u", dir("b", file("big.iso", 8)))
	root := analyze.CreateVirtualRootDir(a, b)
	res := newClassifier(t, Config{}).Analyze(root, nil)

	assert.Equal(t, Totals{
		BuildArtifact: {Usage: 4, Size: 4},
		Installer:     {Usage: 8, Size: 8},
	}, res.Totals(root))
}

func TestGitIgnoreSignal(t *testing.T) {
	base := t.TempDir()
	repoDir := filepath.Join(base, "repo")
	require.NoError(t, os.MkdirAll(filepath.Join(repoDir, "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte("# c\nout/\n*.log\n!keep.log\ndist\n.venv\n*.gguf\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, "sub", ".gitignore"), []byte("local/\n"), 0o644))

	root := build(base, dir("repo",
		dir(".git", file("HEAD", 1)),
		file(".gitignore", 1),
		file("package.json", 1),
		file("pyproject.toml", 1),
		dir(".venv", file("v", 7)),
		file("model.gguf", 8),
		dir("out", file("o", 10)),
		file("app.log", 2),
		file("keep.log", 3),
		dir("dist", file("d", 4)),
		dir("sub", file(".gitignore", 1), dir("local", file("l", 5))),
		dir("src", file("main.go", 6)),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	tests := []struct {
		path       []string
		matched    bool
		category   Category
		confidence Confidence
	}{
		{[]string{"out"}, true, GitIgnored, Review},
		{[]string{"app.log"}, true, GitIgnored, Review},
		{[]string{"keep.log"}, false, "", ""},
		// build output that is also git-ignored is upgraded to safe
		{[]string{"dist"}, true, BuildArtifact, Safe},
		// other matches keep their confidence: being ignored does not make
		// them regenerable
		{[]string{".venv"}, true, BuildArtifact, Review},
		{[]string{"model.gguf"}, true, MLModel, Review},
		{[]string{"sub", "local"}, true, GitIgnored, Review},
		{[]string{"src"}, false, "", ""},
		{[]string{".git"}, false, "", ""},
	}
	for _, tt := range tests {
		m, ok := res.Match(child(t, root, tt.path...))
		assert.Equal(t, tt.matched, ok, tt.path)
		assert.Equal(t, tt.category, m.Category, tt.path)
		assert.Equal(t, tt.confidence, m.Confidence, tt.path)
	}
}

func TestNoRepoNoGitIgnoreSignal(t *testing.T) {
	base := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(base, "plain"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(base, "plain", ".gitignore"), []byte("out/\n"), 0o644))

	root := build(base, dir("plain", file(".gitignore", 1), dir("out", file("o", 10))))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	_, ok := res.Match(child(t, root, "out"))
	assert.False(t, ok)
}

// remove takes it out of the tree and reports it, as a deletion does.
func remove(res *Result, it fs.Item) {
	it.GetParent().(*analyze.Dir).RemoveFile(it)
	res.Forget(it)
}

func TestForgetSubtractsFromAncestors(t *testing.T) {
	root := build("/home", dir("u",
		dir("p", file("package.json", 1), dir("node_modules", file("x", 100)), file("a.gguf", 40), file("notes.txt", 2)),
		file("b.gguf", 60),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)
	before := res.Totals(root)

	modules := child(t, root, "p", "node_modules")
	remove(res, modules)

	_, ok := res.Match(modules)
	assert.False(t, ok)
	assert.Equal(t, Totals{MLModel: {Usage: 40, Size: 40}}, res.Totals(child(t, root, "p")))
	assert.Equal(t, Totals{MLModel: {Usage: 100, Size: 100}}, res.Totals(root))
	// maps handed out earlier are not modified
	assert.Equal(t, int64(100), before[BuildArtifact].Usage)

	remove(res, child(t, root, "p", "a.gguf"))
	assert.Nil(t, res.Totals(child(t, root, "p")))

	// forgetting an item without candidates changes nothing
	remove(res, child(t, root, "p", "notes.txt"))
	assert.Equal(t, Totals{MLModel: {Usage: 60, Size: 60}}, res.Totals(root))
}

func TestForgetMarkerReclassifiesSiblings(t *testing.T) {
	root := build("/home", dir("u",
		dir("p", file("package.json", 1), dir("node_modules", file("x", 100)), file("a.gguf", 40)),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)
	before := res.Totals(root)

	remove(res, child(t, root, "p", "package.json"))

	_, ok := res.Match(child(t, root, "p", "node_modules"))
	assert.False(t, ok, "node_modules without package.json is no build artifact")
	assert.Equal(t, Totals{MLModel: {Usage: 40, Size: 40}}, res.Totals(child(t, root, "p")))
	assert.Equal(t, Totals{MLModel: {Usage: 40, Size: 40}}, res.Totals(root))
	assert.Equal(t, int64(100), before[BuildArtifact].Usage)
}

func TestForgetGitignoreReclassifiesBelowIt(t *testing.T) {
	base := t.TempDir()
	repoDir := filepath.Join(base, "repo")
	require.NoError(t, os.MkdirAll(filepath.Join(repoDir, "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, ".gitignore"), []byte("*.log\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, "sub", ".gitignore"), []byte("out/\n"), 0o644))

	root := build(base, dir("repo",
		dir(".git", file("HEAD", 1)),
		file(".gitignore", 1),
		dir("sub", file(".gitignore", 1), dir("out", dir("o", file("x", 10))), file("a.log", 2)),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)
	require.Equal(t, Totals{GitIgnored: {Usage: 12, Size: 12}}, res.Totals(root))

	gitignore := child(t, root, "sub", ".gitignore")
	require.NoError(t, os.Remove(filepath.Join(repoDir, "sub", ".gitignore")))
	remove(res, gitignore)

	_, ok := res.Match(child(t, root, "sub", "out"))
	assert.False(t, ok)
	m, ok := res.Match(child(t, root, "sub", "a.log"))
	require.True(t, ok, "patterns of the .gitignore files above still apply")
	assert.Equal(t, GitIgnored, m.Category)
	assert.Equal(t, Totals{GitIgnored: {Usage: 2, Size: 2}}, res.Totals(root))
}

func TestForgetInsideUnitKeepsClassification(t *testing.T) {
	root := build("/home", dir("u",
		dir("p", file("package.json", 1), dir("node_modules", dir("dep", file("package.json", 1), file("i", 9)))),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	remove(res, child(t, root, "p", "node_modules", "dep", "package.json"))

	m, ok := res.Match(child(t, root, "p", "node_modules"))
	require.True(t, ok)
	assert.Equal(t, BuildArtifact, m.Category)
	assert.Equal(t, Totals{BuildArtifact: {Usage: 9, Size: 9}}, res.Totals(root))
}

func TestForgetMarkerInsideSplitDirectory(t *testing.T) {
	root := build("/home", dir("u",
		dir(".cache", dir("lm-studio",
			dir("models", file("m", 50)),
			dir("app", file("package.json", 1), dir("node_modules", file("n", 7))),
		)),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)
	require.Equal(t, Totals{MLModel: {Usage: 50, Size: 50}, AppCache: {Usage: 8, Size: 8}}, res.Totals(root))

	// app is a unit carried from the split lm-studio directory, so nothing in
	// it is classified on its own and a marker inside it changes nothing
	remove(res, child(t, root, ".cache", "lm-studio", "app", "package.json"))
	assert.Equal(t, Totals{MLModel: {Usage: 50, Size: 50}, AppCache: {Usage: 7, Size: 7}}, res.Totals(root))
}

func TestPathRulesUnderVirtualRoot(t *testing.T) {
	// scanning several paths puts them under the virtual top level dir, whose
	// own name must not leak into the paths path rules are matched against
	goDir := build(home, dir("go", dir("pkg", dir("mod", file("m", 30)))))
	gradle := build(home, dir(".gradle", dir("caches", file("c", 20))))
	root := analyze.CreateVirtualRootDir(goDir, gradle)
	res := newClassifier(t, Config{}).Analyze(root, nil)

	assert.Equal(t, Totals{PackageCache: {Usage: 50, Size: 50}}, res.Totals(root))
	m, ok := res.Match(child(t, goDir, "pkg", "mod"))
	require.True(t, ok)
	assert.Equal(t, PackageCache, m.Category)
}

func TestDefaultCacheAndToolchainRules(t *testing.T) {
	root := build("/home", dir("u",
		dir(".cache", dir("uv", file("u", 1)), dir("thumbs", file("t", 1))),
		dir(".gradle", dir("wrapper", dir("dists", file("d", 1))), dir("caches", file("c", 1))),
		dir(".rustup", dir("toolchains", file("r", 1))),
		dir(".bun", dir("install", dir("global", file("package.json", 1), dir("node_modules", file("n", 1))))),
		dir("Library", dir("Caches", dir("go-build", file("g", 1)))),
		dir("app", dir("App.xcodeproj", file("p", 1)), dir("DerivedData", file("d", 1))),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	tests := []struct {
		path     []string
		category Category
	}{
		{[]string{".cache", "uv"}, PackageCache},
		{[]string{".cache", "thumbs"}, AppCache},
		{[]string{".gradle", "wrapper", "dists"}, PackageCache},
		{[]string{".gradle", "caches"}, PackageCache},
		{[]string{".rustup", "toolchains"}, Toolchain},
		// global installs are not build artifacts despite their package.json
		{[]string{".bun", "install", "global"}, Toolchain},
		{[]string{"Library", "Caches", "go-build"}, PackageCache},
		// glob marker: next to *.xcodeproj
		{[]string{"app", "DerivedData"}, BuildArtifact},
	}
	for _, tt := range tests {
		m, ok := res.Match(child(t, root, tt.path...))
		assert.True(t, ok, tt.path)
		assert.Equal(t, tt.category, m.Category, tt.path)
	}
}

func TestForgetInsideMatchedDirectory(t *testing.T) {
	root := build("/home", dir("u",
		dir(".cache", dir("uv", dir("archive", file("a", 30), file("b", 20)))),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)
	require.Equal(t, Totals{PackageCache: {Usage: 50, Size: 50}}, res.Totals(root))

	archive := child(t, root, ".cache", "uv", "archive").(*analyze.Dir)
	a := child(t, archive, "a")
	res.Forget(a)
	archive.RemoveFile(a)

	assert.Equal(t, Totals{PackageCache: {Usage: 20, Size: 20}}, res.Totals(root))
	assert.Equal(t, Totals{PackageCache: {Usage: 20, Size: 20}}, res.Totals(child(t, root, ".cache", "uv")))
}

func TestMoreSpecificPathRuleSplitsUnit(t *testing.T) {
	root := build("/home", dir("u",
		dir(".cache", dir("lm-studio",
			dir("models", file("m.gguf", 50)),
			dir("logs", file("l", 3)),
			file("state.json", 2),
		)),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	_, ok := res.Match(child(t, root, ".cache", "lm-studio"))
	assert.False(t, ok, "a directory holding a more specific rule's path is not a unit")

	m, ok := res.Match(child(t, root, ".cache", "lm-studio", "models"))
	require.True(t, ok)
	assert.Equal(t, MLModel, m.Category)
	assert.Equal(t, Review, m.Confidence)
	assert.False(t, m.Inherited)

	for _, name := range []string{"logs", "state.json"} {
		m, ok := res.Match(child(t, root, ".cache", "lm-studio", name))
		require.True(t, ok, name)
		assert.Equal(t, AppCache, m.Category, name)
		assert.Equal(t, Review, m.Confidence, name)
	}
	assert.Equal(t, Totals{
		MLModel:  {Usage: 50, Size: 50},
		AppCache: {Usage: 5, Size: 5},
	}, res.Totals(child(t, root, ".cache", "lm-studio")))
}

// Older LM Studio versions keep all their data in ~/.cache/lm-studio, chats
// included: only its models are re-downloadable, nothing in it is safe.
func TestLMStudioDataIsNoSafeCache(t *testing.T) {
	root := build("/home", dir("u",
		dir(".cache", dir("lm-studio",
			dir("models", file("m.gguf", 50)),
			dir("conversations", file("chat.json", 3)),
			dir("user-files", file("u", 4)),
			dir("config-presets", file("p", 1)),
		)),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)

	for _, name := range []string{"conversations", "user-files", "config-presets"} {
		m, ok := res.Match(child(t, root, ".cache", "lm-studio", name))
		require.True(t, ok, name)
		assert.Equal(t, Review, m.Confidence, name)
		assert.Contains(t, m.Hint, "conversations", name)
	}
	m, ok := res.Match(child(t, root, ".cache", "lm-studio", "models"))
	require.True(t, ok)
	assert.Equal(t, MLModel, m.Category)
}

func TestExclusionSplitsUnit(t *testing.T) {
	root := build("/home", dir("u",
		dir("Library", dir("Caches", dir("foo",
			dir("keep", file("k", 40)),
			dir("tmp", dir("deep", file("t", 6))),
		))),
	))
	res := newClassifier(t, Config{Exclude: []string{"~/Library/Caches/foo/keep"}}).Analyze(root, nil)

	_, ok := res.Match(child(t, root, "Library", "Caches", "foo"))
	assert.False(t, ok)

	keep := child(t, root, "Library", "Caches", "foo", "keep")
	_, ok = res.Match(keep)
	assert.False(t, ok, "an excluded path inside a matched directory is no candidate")
	_, ok = res.Match(child(t, keep, "k"))
	assert.False(t, ok, "nor is anything below it")

	m, ok := res.Match(child(t, root, "Library", "Caches", "foo", "tmp"))
	require.True(t, ok)
	assert.Equal(t, AppCache, m.Category)
	assert.False(t, m.Inherited)

	assert.Equal(t, Totals{AppCache: {Usage: 6, Size: 6}}, res.Totals(root))
}

func TestGlobPathRuleSplitsUnit(t *testing.T) {
	root := build("/home", dir("u",
		dir("projects", dir("a",
			file("package.json", 1),
			dir("node_modules", dir("models", file("w", 20)), dir("lib", file("l", 4))),
		)),
	))
	res := newClassifier(t, Config{
		Rules: []Rule{{Category: MLModel, Path: "~/projects/*/node_modules/models"}},
	}).Analyze(root, nil)

	modules := child(t, root, "projects", "a", "node_modules")
	_, ok := res.Match(modules)
	assert.False(t, ok)

	m, ok := res.Match(child(t, modules, "models"))
	require.True(t, ok)
	assert.Equal(t, MLModel, m.Category)

	m, ok = res.Match(child(t, modules, "lib"))
	require.True(t, ok)
	assert.Equal(t, BuildArtifact, m.Category)
}

func TestForgetMarkerInSplitDirectoryCarriesItsMatch(t *testing.T) {
	root := build("/home", dir("u",
		dir(".cache", dir("lm-studio",
			dir("models", file("m", 50)),
			file("package.json", 1),
			dir("node_modules", file("n", 7)),
		)),
	))
	res := newClassifier(t, Config{}).Analyze(root, nil)
	modules := child(t, root, ".cache", "lm-studio", "node_modules")
	m, _ := res.Match(modules)
	require.Equal(t, BuildArtifact, m.Category)

	remove(res, child(t, root, ".cache", "lm-studio", "package.json"))

	m, ok := res.Match(modules)
	require.True(t, ok)
	assert.Equal(t, AppCache, m.Category, "without its marker it gets the split directory's match")
	assert.Equal(t, Totals{MLModel: {Usage: 50, Size: 50}, AppCache: {Usage: 7, Size: 7}}, res.Totals(root))
}

func TestRootExcludeAndUnder(t *testing.T) {
	root := build("/", dir("tmp", file("model.gguf", 100)))
	model := child(t, root, "model.gguf")

	resUnder := newClassifier(t, Config{
		Rules: []Rule{{Category: MLModel, Confidence: Review, File: "*.gguf", Under: "/"}},
	}).Analyze(root, nil)
	m, ok := resUnder.Match(model)
	require.True(t, ok)
	assert.Equal(t, MLModel, m.Category)

	resExcluded := newClassifier(t, Config{
		Exclude: []string{"/"},
	}).Analyze(root, nil)
	_, ok = resExcluded.Match(model)
	assert.False(t, ok)
}

func TestRootPathRuleSplitsForSpecificDescendant(t *testing.T) {
	root := build("", dir("/", file("other", 25), dir("tmp", dir("models", file("m", 100)))))
	res := newClassifier(t, Config{
		Rules: []Rule{
			{Category: AppCache, Path: "/"},
			{Category: MLModel, Path: "/*/models"},
		},
	}).Analyze(root, nil)

	_, matched := res.Match(root)
	assert.False(t, matched, "root must not be a single cleanup candidate")
	assert.Equal(t, Totals{AppCache: {Usage: 25, Size: 25}, MLModel: {Usage: 100, Size: 100}}, res.Totals(root))
}

func TestInvalidMarkerGlobRejected(t *testing.T) {
	_, err := NewClassifier(Config{
		Rules: []Rule{{Category: BuildArtifact, Confidence: Safe, Dir: "out", Markers: []string{"[bad"}}},
	}, "/home/u")
	assert.Error(t, err)
}
