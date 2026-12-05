import { useCallback, useEffect, useMemo, useState } from 'react';
import type { CategoriesResponse, Category, Node } from '../types';
import { fetchCategories, fetchTree } from '../api';
import { deletionStateOf, useGduModel } from '../model';
import { TreeMap } from './TreeMap';
import { DeleteConfirmModal } from './DeleteConfirmModal';
import { useItemActions } from '../useItemActions';
import { CategoryLegend } from './CategoryLegend';
import type { TreeLayoutRect } from './treemap/treeLayout';
import type { TileFocus } from './TreeMap';
import {
  CATEGORY_COLORS,
  NEUTRAL_COLOR,
  CATEGORY_NODE_PREFIX,
  PROJECTIONS,
  ageColor,
  ageText,
  candidateSummary,
  cleanupColor,
  containsCategory,
  isCategoryNode,
} from '../cleanup';

// TreeMapView owns everything specific to the treemap: fetching (and
// caching, via the model) the recursive tree, node selection, and the
// delete/reveal action workflow. None of this is needed by the donut/table
// views, so it does not live in the shared model.
export function TreeMapView() {
  const {
    currentPath,
    effectiveApparent,
    useSIPrefix,
    colorMap,
    hoveredPath,
    setHoveredPath,
    navigateToPath,
    status,
    view,
    treeRoot,
    treePath,
    setTree,
    projection,
    setProjection,
    deletions,
    showHelp,
  } = useGduModel();

  const [treeLoading, setTreeLoading] = useState(false);
  const [treeError, setTreeError] = useState<string | null>(null);
  const [selectedNode, setSelectedNode] = useState<Node | null>(null);
  const [categories, setCategories] = useState<CategoriesResponse | null>(null);
  const [categoriesError, setCategoriesError] = useState<string | null>(null);
  const [categoryFilter, setCategoryFilter] = useState<Category | null>(null);

  const byCategory = projection === 'category';
  const showsCategories = projection === 'cleanup' || byCategory;
  // The tree grouped by category is cached under its own key, so switching projections
  // back and forth does not mix up the two shapes of the same directory.
  const treeKey = byCategory ? CATEGORY_NODE_PREFIX + currentPath : currentPath;

  // Reset selection whenever the directory changes.
  useEffect(() => {
    setSelectedNode(null);
    setCategoryFilter(null);
  }, [currentPath]);

  // Category totals are scoped to the current directory. While the
  // classification runs, the legend says so instead.
  const classifying = status.classifying;
  useEffect(() => {
    if (view !== 'treemap' || !showsCategories || currentPath === null) {
      return;
    }
    let cancelled = false;
    setCategories(null);
    setCategoriesError(null);
    if (classifying) {
      return;
    }
    fetchCategories(currentPath)
      .then((resp) => {
        if (!cancelled) {
          setCategories(resp);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setCategoriesError(err instanceof Error ? err.message : String(err));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [currentPath, showsCategories, view, classifying]);

  // Load (and cache, via the model) the recursive tree for the current
  // directory. Cached in the model rather than here so toggling back to this
  // view for the same path does not re-fetch.
  useEffect(() => {
    if (view !== 'treemap' || currentPath === null) {
      setTreeLoading(false);
      return;
    }
    if (treePath === treeKey || (byCategory && classifying)) {
      setTreeLoading(false);
      setTreeError(null);
      return;
    }
    let cancelled = false;
    setTreeLoading(true);
    setTreeError(null);
    fetchTree(currentPath, byCategory)
      .then((root) => {
        if (!cancelled) {
          setTree(treeKey, root);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setTreeError(err instanceof Error ? err.message : String(err));
        }
      })
      .finally(() => {
        if (!cancelled) {
          setTreeLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [currentPath, treePath, treeKey, byCategory, classifying, view, setTree]);

  const actions = useItemActions();

  // A deleted item stays on screen, but can no longer be acted on.
  useEffect(() => {
    if (selectedNode && deletionStateOf(deletions, selectedNode.path)) {
      setSelectedNode(null);
    }
  }, [deletions, selectedNode]);
  const { deleteCandidate, reveal, requestDelete: requestDeleteNode } = actions;

  const revealSelected = useCallback(async () => {
    if (selectedNode) {
      await reveal(selectedNode);
    }
  }, [reveal, selectedNode]);

  const requestDelete = useCallback(() => {
    if (selectedNode) {
      requestDeleteNode(selectedNode);
    }
  }, [requestDeleteNode, selectedNode]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      if (target && ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)) {
        return;
      }
      if (deleteCandidate || showHelp) {
        return;
      }
      // Ctrl+D and Cmd+D bookmark the page, Ctrl+O and Cmd+O open a file:
      // they belong to the browser and must not delete or reveal anything
      if (event.ctrlKey || event.metaKey || event.altKey) {
        return;
      }
      if (event.key === 'Escape' && categoryFilter) {
        event.preventDefault();
        setCategoryFilter(null);
      } else if (event.code === 'KeyP') {
        event.preventDefault();
        const index = PROJECTIONS.findIndex((p) => p.id === projection);
        setProjection(PROJECTIONS[(index + 1) % PROJECTIONS.length].id);
      } else if (event.code === 'KeyO' && selectedNode) {
        event.preventDefault();
        void revealSelected();
      } else if (
        // Deliberately not Backspace: every desktop file manager binds it to
        // "go up one level", so a user reaching for it here would expect to
        // navigate, not to destroy the selected item. The help modal lists
        // only D and Delete.
        (event.code === 'KeyD' || event.key === 'Delete') &&
        selectedNode &&
        status.deleteAllowed
      ) {
        event.preventDefault();
        requestDelete();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    deleteCandidate,
    showHelp,
    requestDelete,
    revealSelected,
    selectedNode,
    status.deleteAllowed,
    projection,
    setProjection,
    categoryFilter,
  ]);

  const labels = useMemo(
    () => new Map((categories?.categories ?? []).map((c) => [c.id, c.label])),
    [categories],
  );
  const now = useMemo(() => Date.now() / 1000, [treeRoot]);

  const colorFor = useMemo(() => {
    switch (projection) {
      case 'cleanup':
        return (rect: TreeLayoutRect) => cleanupColor(rect.node, effectiveApparent);
      case 'age':
        return (rect: TreeLayoutRect) => ageColor(rect.node.mtime, now);
      case 'category':
        return (rect: TreeLayoutRect) => {
          const category = rect.colorPath.slice(CATEGORY_NODE_PREFIX.length) as Category;
          return CATEGORY_COLORS[category] ?? NEUTRAL_COLOR;
        };
      default:
        return undefined;
    }
  }, [projection, effectiveApparent, now]);

  const focus = useMemo(() => {
    if (!showsCategories || !categoryFilter) {
      return undefined;
    }
    return (node: Node): TileFocus => {
      if (isCategoryNode(node)) {
        return node.category === categoryFilter ? 'contains' : 'none';
      }
      if (node.category === categoryFilter) {
        return 'match';
      }
      return containsCategory(node, categoryFilter) ? 'contains' : 'none';
    };
  }, [showsCategories, categoryFilter]);

  const tooltipDetail = useMemo(() => {
    if (projection === 'location') {
      return undefined;
    }
    if (projection === 'age') {
      return (node: Node) => ageText(node.mtime, now);
    }
    return (node: Node) => {
      if (isCategoryNode(node)) {
        return null;
      }
      const summary = candidateSummary(node, effectiveApparent, useSIPrefix, labels, now);
      return [summary, node.hint].filter(Boolean).join(' — ') || null;
    };
  }, [projection, effectiveApparent, useSIPrefix, labels, now]);

  // Synthetic category nodes of the tree grouped by category are not items: they can be
  // neither selected for an action nor opened.
  const selectNode = useCallback(
    (node: Node) => {
      if (!isCategoryNode(node) && !deletionStateOf(deletions, node.path)) {
        setSelectedNode(node);
      }
    },
    [deletions],
  );
  const openPath = useCallback(
    (path: string) => {
      if (!path.startsWith(CATEGORY_NODE_PREFIX)) {
        navigateToPath(path);
      }
    },
    [navigateToPath],
  );

  return (
    <>
      <section className={`chart-panel ${projection === 'location' ? '' : 'with-legend'}`}>
        <CategoryLegend
          projection={projection}
          categories={categories}
          error={categoriesError}
          apparent={effectiveApparent}
          useSIPrefix={useSIPrefix}
          filter={categoryFilter}
          onFilter={setCategoryFilter}
        />
        {treeRoot && treePath === treeKey ? (
          <TreeMap
            root={treeRoot}
            apparent={effectiveApparent}
            useSIPrefix={useSIPrefix}
            colorMap={colorMap}
            hoveredPath={hoveredPath}
            selectedPath={selectedNode?.path ?? null}
            onHover={setHoveredPath}
            onSelect={selectNode}
            onOpen={openPath}
            colorFor={colorFor}
            focus={focus}
            focusColor={categoryFilter ? CATEGORY_COLORS[categoryFilter] : undefined}
            tooltipDetail={tooltipDetail}
            deletions={deletions}
            dimOnHover={projection === 'location'}
          />
        ) : (
          <div className="treemap-loading">
            {treeLoading && <span className="spinner compact" />}
            <span>
              {treeError ? 'Treemap unavailable' : byCategory && classifying ? 'Classifying…' : 'Loading treemap…'}
            </span>
          </div>
        )}
      </section>

      <DeleteConfirmModal actions={actions} />
    </>
  );
}
