import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import * as api from './api';
import type { NodeResponse, Status, TreeNode } from './types';
import { CATEGORY_COLORS } from './cleanup';

vi.mock('./api');
// the token is read for real, from the session storage the tests set
const actualApi = await vi.importActual<typeof import('./api')>('./api');

const root = '/tmp/root';
const status: Status = {
  state: 'done',
  rootPath: root,
  progress: { currentItem: '', itemCount: 2, totalUsage: 100 },
  showApparentSize: false,
  showRelativeSize: false,
  useSIPrefix: false,
  deleteAllowed: true,
  classifying: false,
};
const nodeResponse: NodeResponse = {
  node: {
    name: 'root',
    path: root,
    isDir: true,
    size: 100,
    usage: 100,
    itemCount: 2,
    mtime: 0,
  },
  breadcrumbs: [],
  children: [
    {
      name: 'folder',
      path: `${root}/folder`,
      isDir: true,
      size: 70,
      usage: 70,
      itemCount: 1,
      mtime: 0,
    },
    {
      name: 'file.txt',
      path: `${root}/file.txt`,
      isDir: false,
      size: 30,
      usage: 30,
      itemCount: 1,
      mtime: 0,
    },
  ],
};
const treeResponse: TreeNode = {
  ...nodeResponse.node,
  children: [
    {
      ...nodeResponse.children[0],
      children: [
        {
          name: 'nested.bin',
          path: `${root}/folder/nested.bin`,
          isDir: false,
          size: 50,
          usage: 50,
          itemCount: 1,
          mtime: 0,
          children: [],
        },
      ],
    },
    { ...nodeResponse.children[1], children: [] },
  ],
};

beforeEach(() => {
  window.sessionStorage.clear();
  // index.html extracts the URL token before the React bundle loads.
  window.sessionStorage.setItem('gdu.actionToken', 'test-token');
  window.history.pushState({}, '', '/');
  vi.mocked(api.fetchStatus).mockResolvedValue(status);
  vi.mocked(api.fetchNode).mockResolvedValue(nodeResponse);
  vi.mocked(api.fetchTree).mockResolvedValue(treeResponse);
  vi.mocked(api.subscribeStatus).mockReturnValue(() => undefined);
  vi.mocked(api.storedActionToken).mockImplementation(actualApi.storedActionToken);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.pushState({}, '', '/');
  window.sessionStorage.clear();
});

describe('connecting', () => {
  it('tells why the analysis cannot be loaded', async () => {
    vi.mocked(api.fetchStatus).mockRejectedValue(
      new Error('this page has no valid access token: open the URL gdu printed'),
    );

    render(<App />);

    expect(await screen.findByText('Cannot load the analysis')).toBeTruthy();
    expect(screen.getByText(/open the URL gdu printed/)).toBeTruthy();
  });
});

describe('chart view', () => {
  it('keeps the donut table and switches to a full treemap with an inverse label', async () => {
    render(<App />);

    const toggle = await screen.findByRole('button', { name: 'Treemap' });
    expect(screen.getByRole('table')).toBeTruthy();
    expect(api.fetchTree).not.toHaveBeenCalled();

    fireEvent.click(toggle);

    await waitFor(() => expect(screen.getByRole('button', { name: 'Donut' })).toBeTruthy());
    await waitFor(() => expect(api.fetchTree).toHaveBeenCalledWith(root, false));
    expect(screen.getByRole('img', { name: 'Directory size treemap' })).toBeTruthy();
    expect(screen.getByRole('button', { name: /nested\.bin/ })).toBeTruthy();
    expect(screen.queryByRole('table')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Donut' }));
    fireEvent.click(screen.getByRole('button', { name: 'Treemap' }));
    expect(api.fetchTree).toHaveBeenCalledTimes(1);
  });
});

describe('action token', () => {
  it('keeps the token across reloads', async () => {
    vi.mocked(api.revealNode).mockResolvedValue(undefined);
    const firstRender = render(<App />);
    await screen.findByRole('table');

    firstRender.unmount();

    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyO' });

    await waitFor(() =>
      expect(api.revealNode).toHaveBeenCalledWith(`${root}/file.txt`, 'test-token'),
    );
  });
});

describe('missing action token', () => {
  it('explains that actions are unavailable instead of firing a doomed request', async () => {
    // No token in storage: index.html found none in the URL, or storage is
    // unavailable. Every action would come back as a bare 403.
    window.sessionStorage.clear();
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyO' });

    expect(await screen.findByText(/no action token/i)).toBeTruthy();
    expect(api.revealNode).not.toHaveBeenCalled();
  });
});

describe('treemap actions', () => {
  it('reveals and deletes only the selected item, with session-only confirmation', async () => {
    vi.mocked(api.revealNode).mockResolvedValue(undefined);
    vi.mocked(api.deleteNode).mockResolvedValue(undefined);
    const firstRender = render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    const file = await screen.findByRole('button', { name: /file\.txt/ });
    fireEvent.click(file);

    fireEvent.keyDown(window, { code: 'KeyO' });
    await waitFor(() => expect(api.revealNode).toHaveBeenCalledWith(`${root}/file.txt`, 'test-token'));

    fireEvent.keyDown(window, { code: 'KeyD' });
    expect(screen.getByRole('dialog', { name: 'Delete item' })).toBeTruthy();
    expect(screen.getByText(`${root}/file.txt`)).toBeTruthy();
    expect(screen.queryByText('file.txt', { selector: 'strong' })).toBeNull();
    fireEvent.click(screen.getByRole('checkbox', { name: 'Do not ask again this session' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete Permanently' }));
    await waitFor(() =>
      expect(api.deleteNode).toHaveBeenCalledWith(`${root}/file.txt`, 'test-token', 'permanent'),
    );
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /file\.txt/ }).getAttribute('data-deletion')).toBe(
        'deleted',
      ),
    );

    // a deleted item can no longer be selected or deleted again
    fireEvent.click(screen.getByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });
    expect(api.deleteNode).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole('button', { name: /nested\.bin/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });
    await waitFor(() => expect(api.deleteNode).toHaveBeenCalledTimes(2));
    expect(api.deleteNode).toHaveBeenLastCalledWith(
      `${root}/folder/nested.bin`,
      'test-token',
      'permanent',
    );
    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();

    firstRender.unmount();
    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });

    await waitFor(() => expect(api.deleteNode).toHaveBeenCalledTimes(3));
    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();
  });

  it('ignores browser shortcuts such as Ctrl+D and Cmd+D', async () => {
    vi.mocked(api.revealNode).mockResolvedValue(undefined);
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    for (const modifier of [{ ctrlKey: true }, { metaKey: true }, { altKey: true }]) {
      for (const key of [{ code: 'KeyD' }, { key: 'Delete' }, { code: 'KeyO' }]) {
        const notCancelled = fireEvent.keyDown(window, { ...key, ...modifier });

        expect(notCancelled).toBe(true);
        expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();
      }
    }
    expect(api.revealNode).not.toHaveBeenCalled();

    fireEvent.keyDown(window, { code: 'KeyD' });
    expect(screen.getByRole('dialog', { name: 'Delete item' })).toBeTruthy();
  });

  it('moves focus between the delete modal buttons with the arrow keys', async () => {
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });

    const cancel = screen.getByRole('button', { name: 'Cancel' });
    const trash = screen.getByRole('button', { name: 'Move to Trash' });
    const permanent = screen.getByRole('button', { name: 'Delete Permanently' });
    expect(document.activeElement).toBe(cancel);

    fireEvent.keyDown(window, { key: 'ArrowRight' });
    expect(document.activeElement).toBe(trash);

    fireEvent.keyDown(window, { key: 'ArrowRight' });
    expect(document.activeElement).toBe(permanent);

    fireEvent.keyDown(window, { key: 'ArrowRight' });
    expect(document.activeElement).toBe(cancel);

    fireEvent.keyDown(window, { key: 'ArrowLeft' });
    expect(document.activeElement).toBe(permanent);
  });

  it('opens the delete confirmation via the Delete key, same as the D shortcut', async () => {
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));

    fireEvent.keyDown(window, { key: 'Delete' });
    expect(screen.getByRole('dialog', { name: 'Delete item' })).toBeTruthy();
  });

  it('does not delete on Backspace, which file managers bind to "go up"', async () => {
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));

    fireEvent.keyDown(window, { key: 'Backspace' });
    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();
  });

  it('remembers the skip-confirmation choice across a reload', async () => {
    vi.mocked(api.deleteNode).mockResolvedValue(undefined);
    const first = render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });
    fireEvent.click(screen.getByRole('checkbox', { name: 'Do not ask again this session' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete Permanently' }));
    await waitFor(() => expect(api.deleteNode).toHaveBeenCalledTimes(1));

    first.unmount();

    // The reload must not silently start re-prompting.
    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });

    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();
    await waitFor(() => expect(api.deleteNode).toHaveBeenCalledTimes(2));
  });

  it('moves the item to the trash without affecting the permanent-delete skip choice', async () => {
    vi.mocked(api.deleteNode).mockResolvedValue(undefined);
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });
    fireEvent.click(screen.getByRole('button', { name: 'Move to Trash' }));

    await waitFor(() =>
      expect(api.deleteNode).toHaveBeenCalledWith(`${root}/file.txt`, 'test-token', 'trash'),
    );
  });

  it('opens shortcut help with question mark, without treemap-only shortcuts in donut view', async () => {
    render(<App />);
    await screen.findByRole('button', { name: 'Treemap' });

    fireEvent.keyDown(window, { key: '?' });

    expect(screen.getByRole('dialog', { name: 'Keyboard shortcuts' })).toBeTruthy();
    // Reveal/Delete/Click only work in the treemap view (see TreeMapView),
    // so listing them here would be misleading while looking at the donut.
    expect(screen.queryByText('Reveal selected item')).toBeNull();
  });

  it('includes the treemap-only shortcuts in help when viewing the treemap', async () => {
    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    await screen.findByRole('img', { name: 'Directory size treemap' });

    fireEvent.keyDown(window, { key: '?' });

    expect(screen.getByRole('dialog', { name: 'Keyboard shortcuts' })).toBeTruthy();
    expect(screen.getByText('Reveal selected item')).toBeTruthy();
  });

  it('asks for the order of the size metric being shown', async () => {
    render(<App />);
    const toggle = await screen.findByRole('button', { name: 'Disk usage' });
    await waitFor(() => expect(api.fetchNode).toHaveBeenLastCalledWith(root, 'size', 'desc'));

    fireEvent.click(toggle);
    await waitFor(() =>
      expect(api.fetchNode).toHaveBeenLastCalledWith(root, 'apparentSize', 'desc'),
    );
  });

  it('opens a directory only on double-click', async () => {
    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    const folder = await screen.findByRole('button', { name: /folder/ });

    fireEvent.click(folder);
    expect(api.fetchNode).toHaveBeenCalledTimes(1);

    fireEvent.doubleClick(folder);
    await waitFor(() =>
      expect(api.fetchNode).toHaveBeenLastCalledWith(`${root}/folder`, 'size', 'desc'),
    );
    await waitFor(() => expect(api.fetchTree).toHaveBeenLastCalledWith(`${root}/folder`, false));
    fireEvent.keyDown(window, { code: 'KeyD' });
    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();
    expect(api.deleteNode).not.toHaveBeenCalled();
  });

  it('opens the parent directory when double-clicking a nested file', async () => {
    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    const nested = await screen.findByRole('button', { name: /nested\.bin/ });

    fireEvent.doubleClick(nested);
    await waitFor(() =>
      expect(api.fetchNode).toHaveBeenLastCalledWith(`${root}/folder`, 'size', 'desc'),
    );
    await waitFor(() => expect(api.fetchTree).toHaveBeenLastCalledWith(`${root}/folder`, false));
  });

  it('does not offer deletion when the backend disables it', async () => {
    vi.mocked(api.fetchStatus).mockResolvedValue({ ...status, deleteAllowed: false });
    vi.mocked(api.revealNode).mockResolvedValue(undefined);
    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));

    fireEvent.keyDown(window, { code: 'KeyO' });
    await waitFor(() => expect(api.revealNode).toHaveBeenCalledWith(`${root}/file.txt`, 'test-token'));
    fireEvent.keyDown(window, { code: 'KeyD' });

    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();
    expect(api.deleteNode).not.toHaveBeenCalled();
  });

  it('keeps the layout after a deletion and reloads on navigation', async () => {
    vi.mocked(api.deleteNode).mockResolvedValue(undefined);
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    await screen.findByRole('img', { name: 'Directory size treemap' });
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });
    fireEvent.click(screen.getByRole('button', { name: 'Delete Permanently' }));

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /file\.txt/ }).getAttribute('data-deletion')).toBe(
        'deleted',
      ),
    );
    expect(api.fetchTree).toHaveBeenCalledTimes(1);
    expect(api.fetchNode).toHaveBeenCalledTimes(1);

    fireEvent.doubleClick(screen.getByRole('button', { name: /folder/ }));
    await waitFor(() => expect(api.fetchTree).toHaveBeenLastCalledWith(`${root}/folder`, false));
    // the marks belong to the directory they were made in
    expect(screen.queryByRole('button', { name: /file\.txt/ })?.getAttribute('data-deletion') ?? null).toBeNull();
  });

  it('puts the item back when it already disappeared', async () => {
    vi.mocked(api.deleteNode).mockRejectedValue(
      Object.assign(new Error('node not found'), { status: 404 }),
    );
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    fireEvent.click(await screen.findByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });
    fireEvent.click(screen.getByRole('button', { name: 'Delete Permanently' }));

    expect(await screen.findByText('Could not delete file.txt: node not found')).toBeTruthy();
    expect(screen.getByRole('button', { name: /file\.txt/ }).getAttribute('data-deletion')).toBeNull();
    expect(api.fetchNode).toHaveBeenCalledTimes(1);
  });
});

describe('table actions', () => {
  it('reveals a row without navigating into it', async () => {
    vi.mocked(api.revealNode).mockResolvedValue(undefined);
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Reveal folder' }));

    await waitFor(() =>
      expect(api.revealNode).toHaveBeenCalledWith(`${root}/folder`, 'test-token'),
    );
    // The row itself navigates into directories; the button must not.
    expect(api.fetchNode).toHaveBeenCalledTimes(1);
  });

  it('still navigates into a directory when the row itself is clicked', async () => {
    render(<App />);

    fireEvent.click(await screen.findByText('folder', { exact: false, selector: '.name' }));

    await waitFor(() =>
      expect(api.fetchNode).toHaveBeenLastCalledWith(`${root}/folder`, 'size', 'desc'),
    );
  });

  it('confirms before deleting and moves the row to the trash', async () => {
    vi.mocked(api.deleteNode).mockResolvedValue(undefined);
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Delete file.txt' }));
    expect(screen.getByRole('dialog', { name: 'Delete item' })).toBeTruthy();
    expect(screen.getByText(`${root}/file.txt`)).toBeTruthy();
    expect(api.deleteNode).not.toHaveBeenCalled();
    // Opening the dialog from a directory row must not navigate either.
    expect(api.fetchNode).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole('button', { name: 'Move to Trash' }));

    await waitFor(() =>
      expect(api.deleteNode).toHaveBeenCalledWith(`${root}/file.txt`, 'test-token', 'trash'),
    );
    expect(await screen.findByText('· deleted', { exact: false })).toBeTruthy();
    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();
  });

  it('deletes permanently from the dialog', async () => {
    vi.mocked(api.deleteNode).mockResolvedValue(undefined);
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Delete folder' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete Permanently' }));

    await waitFor(() =>
      expect(api.deleteNode).toHaveBeenCalledWith(`${root}/folder`, 'test-token', 'permanent'),
    );
    expect(api.fetchNode).not.toHaveBeenLastCalledWith(`${root}/folder`, 'size', 'desc');
  });

  it('does not delete when the dialog is cancelled', async () => {
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Delete file.txt' }));
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();
    expect(api.deleteNode).not.toHaveBeenCalled();
  });

  it('shares the do-not-ask-again choice with the treemap', async () => {
    vi.mocked(api.deleteNode).mockResolvedValue(undefined);
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Delete file.txt' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'Do not ask again this session' }));
    fireEvent.click(screen.getByRole('button', { name: 'Move to Trash' }));
    await waitFor(() => expect(api.deleteNode).toHaveBeenCalledTimes(1));

    fireEvent.click(await screen.findByRole('button', { name: 'Delete folder' }));

    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();
    await waitFor(() => expect(api.deleteNode).toHaveBeenCalledTimes(2));
    expect(api.deleteNode).toHaveBeenLastCalledWith(`${root}/folder`, 'test-token', 'trash');
  });

  it('shows a deletion made in the table on the cached treemap', async () => {
    vi.mocked(api.deleteNode).mockResolvedValue(undefined);
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    await screen.findByRole('img', { name: 'Directory size treemap' });
    expect(api.fetchTree).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: 'Donut' }));

    fireEvent.click(await screen.findByRole('button', { name: 'Delete file.txt' }));
    fireEvent.click(screen.getByRole('button', { name: 'Move to Trash' }));
    await waitFor(() => expect(api.deleteNode).toHaveBeenCalledTimes(1));

    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /file\.txt/ }).getAttribute('data-deletion')).toBe(
        'deleted',
      ),
    );
    expect(api.fetchTree).toHaveBeenCalledTimes(1);
  });

  it('shows the error when the delete fails', async () => {
    vi.mocked(api.deleteNode).mockRejectedValue(new Error('deletion is disabled'));
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Delete file.txt' }));
    fireEvent.click(screen.getByRole('button', { name: 'Move to Trash' }));

    expect(await screen.findByText('Could not delete file.txt: deletion is disabled')).toBeTruthy();
  });

  it('hides delete but keeps reveal when the backend disables deletion', async () => {
    vi.mocked(api.fetchStatus).mockResolvedValue({ ...status, deleteAllowed: false });
    vi.mocked(api.revealNode).mockResolvedValue(undefined);
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Reveal file.txt' }));

    await waitFor(() =>
      expect(api.revealNode).toHaveBeenCalledWith(`${root}/file.txt`, 'test-token'),
    );
    expect(screen.queryByRole('button', { name: 'Delete file.txt' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Delete folder' })).toBeNull();
  });

  it('explains that actions are unavailable without an action token', async () => {
    window.sessionStorage.clear();
    render(<App />);

    fireEvent.click(await screen.findByRole('button', { name: 'Reveal file.txt' }));

    expect(await screen.findByText(/no action token/i)).toBeTruthy();
    expect(api.revealNode).not.toHaveBeenCalled();
  });
});

describe('projections', () => {
  const categoriesResponse = {
    total: { usage: 100, size: 100 },
    categories: [{ id: 'ml-model' as const, label: 'ML models', usage: 50, size: 50 }],
  };
  const categoryTreeResponse: TreeNode = {
    ...nodeResponse.node,
    children: [
      {
        name: 'ML models',
        path: 'category:ml-model',
        isDir: true,
        size: 50,
        usage: 50,
        itemCount: 1,
        mtime: 0,
        category: 'ml-model',
        children: [
          {
            name: 'nested.bin',
            path: `${root}/folder/nested.bin`,
            isDir: false,
            size: 50,
            usage: 50,
            itemCount: 1,
            mtime: 0,
            category: 'ml-model',
            confidence: 'review',
            children: [],
          },
        ],
      },
    ],
  };

  beforeEach(() => {
    vi.mocked(api.fetchCategories).mockResolvedValue(categoriesResponse);
  });

  async function openTreemap() {
    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    await screen.findByRole('img', { name: 'Directory size treemap' });
  }

  it('loads category totals for the current directory in the cleanup projection', async () => {
    await openTreemap();
    expect(api.fetchCategories).not.toHaveBeenCalled();

    fireEvent.change(screen.getByRole('combobox', { name: 'Treemap projection' }), {
      target: { value: 'cleanup' },
    });
    await waitFor(() => expect(api.fetchCategories).toHaveBeenCalledWith(root));
    expect(await screen.findByRole('button', { name: /ML models · 50 B · 50%/ })).toBeTruthy();

    fireEvent.doubleClick(screen.getByRole('button', { name: /folder/ }));
    await waitFor(() => expect(api.fetchCategories).toHaveBeenLastCalledWith(`${root}/folder`));
  });

  it('loads the tree grouped by category and keeps category nodes out of actions', async () => {
    vi.mocked(api.fetchTree).mockImplementation((_path, byCategory) =>
      Promise.resolve(byCategory ? categoryTreeResponse : treeResponse),
    );
    await openTreemap();

    fireEvent.change(screen.getByRole('combobox', { name: 'Treemap projection' }), {
      target: { value: 'category' },
    });
    await waitFor(() => expect(api.fetchTree).toHaveBeenLastCalledWith(root, true));
    const group = await screen.findByRole('button', { name: /^ML models, / });

    fireEvent.click(group);
    fireEvent.keyDown(window, { code: 'KeyD' });
    expect(screen.queryByRole('dialog', { name: 'Delete item' })).toBeNull();

    fireEvent.doubleClick(group);
    expect(api.fetchNode).toHaveBeenCalledTimes(1);

    // a real candidate inside the group stays actionable
    fireEvent.click(screen.getByRole('button', { name: /nested\.bin/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });
    expect(await screen.findByRole('dialog', { name: 'Delete item' })).toBeTruthy();
  });

  it('fades the rest of the map on hover only in the location projection', async () => {
    await openTreemap();
    const file = screen.getByRole('button', { name: /file\.txt/ });
    const folder = screen.getByRole('button', { name: /folder/ });

    fireEvent.mouseEnter(file);
    expect(folder.getAttribute('opacity')).toBe('0.42');
    fireEvent.mouseLeave(file);

    fireEvent.change(screen.getByRole('combobox', { name: 'Treemap projection' }), {
      target: { value: 'cleanup' },
    });
    fireEvent.mouseEnter(file);
    expect(folder.getAttribute('opacity')).toBe('1');
  });

  it('singles out the filtered category on the map', async () => {
    const tagged: TreeNode = {
      ...treeResponse,
      children: [
        {
          ...treeResponse.children[0],
          categoryTotals: { 'ml-model': { usage: 50, size: 50 } },
          children: [
            {
              ...treeResponse.children[0].children[0],
              category: 'ml-model',
              confidence: 'review',
            },
          ],
        },
        treeResponse.children[1],
      ],
    };
    vi.mocked(api.fetchTree).mockResolvedValue(tagged);
    await openTreemap();
    fireEvent.change(screen.getByRole('combobox', { name: 'Treemap projection' }), {
      target: { value: 'cleanup' },
    });
    fireEvent.click(await screen.findByRole('button', { name: /ML models · 50 B/ }));

    const nested = screen.getByRole('button', { name: /nested\.bin/ });
    const folder = screen.getByRole('button', { name: /folder/ });
    const file = screen.getByRole('button', { name: /file\.txt/ });
    expect(nested.getAttribute('data-focus')).toBe('match');
    expect(nested.querySelector('rect')?.getAttribute('fill')).toBe(CATEGORY_COLORS['ml-model']);
    expect(nested.querySelector('rect')?.getAttribute('stroke')).toBe('#ffe066');
    expect(folder.getAttribute('data-focus')).toBe('contains');
    expect(folder.getAttribute('opacity')).toBe('1');
    expect(file.getAttribute('data-focus')).toBe('none');
    expect(file.getAttribute('opacity')).toBe('0.14');

    fireEvent.keyDown(window, { key: 'Escape' });
    expect(file.getAttribute('data-focus')).toBeNull();
    expect(file.getAttribute('opacity')).toBe('1');
  });

  it('shows that classification runs and reloads once it is done', async () => {
    let publish: (status: Status) => void = () => undefined;
    vi.mocked(api.subscribeStatus).mockImplementation((onStatus) => {
      publish = onStatus;
      return () => undefined;
    });
    vi.mocked(api.fetchStatus).mockResolvedValue({ ...status, classifying: true });
    await openTreemap();
    expect(screen.getByRole('status').textContent).toBe('classifying…');

    fireEvent.change(screen.getByRole('combobox', { name: 'Treemap projection' }), {
      target: { value: 'category' },
    });
    expect(screen.getByText('Classifying…', { selector: '.treemap-loading span' })).toBeTruthy();
    expect(api.fetchCategories).not.toHaveBeenCalled();
    expect(api.fetchTree).toHaveBeenCalledTimes(1);

    act(() => publish(status));
    await waitFor(() => expect(api.fetchTree).toHaveBeenLastCalledWith(root, true));
    await waitFor(() => expect(api.fetchCategories).toHaveBeenCalledWith(root));
    expect(api.fetchNode).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('cycles projections with P', async () => {
    await openTreemap();
    const select = screen.getByRole('combobox', { name: 'Treemap projection' }) as HTMLSelectElement;
    expect(select.value).toBe('location');

    fireEvent.keyDown(window, { code: 'KeyP' });
    expect(select.value).toBe('cleanup');
    fireEvent.keyDown(window, { code: 'KeyP' });
    expect(select.value).toBe('age');
    expect(screen.getByText('Last change')).toBeTruthy();
  });
});

describe('optimistic deletion', () => {
  function deferred() {
    let resolve!: () => void;
    let reject!: (err: Error) => void;
    const promise = new Promise<void>((res, rej) => {
      resolve = res;
      reject = rej;
    });
    return { promise, resolve, reject };
  }

  beforeEach(() => {
    window.sessionStorage.setItem('gdu.skipDeleteConfirm', 'trash');
  });

  async function openTreemap() {
    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Treemap' }));
    await screen.findByRole('img', { name: 'Directory size treemap' });
  }

  function deleteTile(name: RegExp) {
    fireEvent.click(screen.getByRole('button', { name }));
    fireEvent.keyDown(window, { code: 'KeyD' });
  }

  it('marks items at once and runs deletions in parallel without reloading', async () => {
    const first = deferred();
    const second = deferred();
    vi.mocked(api.deleteNode)
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise);
    await openTreemap();

    deleteTile(/file\.txt/);
    deleteTile(/nested\.bin/);

    expect(api.deleteNode).toHaveBeenCalledTimes(2);
    expect(screen.getByRole('button', { name: /file\.txt/ }).getAttribute('aria-busy')).toBe('true');
    expect(screen.getByRole('status').textContent).toBe('deleting 2…');

    first.resolve();
    await waitFor(() => expect(screen.getByRole('status').textContent).toBe('deleting 1…'));
    expect(api.fetchNode).toHaveBeenCalledTimes(1);

    second.resolve();
    await waitFor(() => expect(screen.queryByRole('status')).toBeNull());
    expect(screen.getByRole('button', { name: /file\.txt/ }).getAttribute('data-deletion')).toBe('deleted');
    // file.txt (30 B) and nested.bin (50 B)
    expect(screen.getByText('freed 80 B')).toBeTruthy();
    expect(api.fetchNode).toHaveBeenCalledTimes(1);
    expect(api.fetchTree).toHaveBeenCalledTimes(1);

    // navigation reloads
    fireEvent.doubleClick(screen.getByRole('button', { name: /folder/ }));
    await waitFor(() => expect(api.fetchNode).toHaveBeenCalledTimes(2));
  });

  it('keeps browsing while a deletion runs and keeps its item marked', async () => {
    const pending = deferred();
    vi.mocked(api.deleteNode).mockReturnValueOnce(pending.promise);
    await openTreemap();

    deleteTile(/nested\.bin/);
    fireEvent.doubleClick(screen.getByRole('button', { name: /folder/ }));
    await waitFor(() => expect(api.fetchNode).toHaveBeenLastCalledWith(`${root}/folder`, 'size', 'desc'));
    await waitFor(() => expect(api.fetchTree).toHaveBeenCalledTimes(2));
    expect(await screen.findByRole('status')).toBeTruthy();
    // the reloaded data still holds the item until the deletion is done
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /nested\.bin/ }).getAttribute('aria-busy')).toBe('true'),
    );

    pending.resolve();
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /nested\.bin/ }).getAttribute('data-deletion')).toBe('deleted'),
    );
    // the data is stale again, so the next navigation reloads
    fireEvent.doubleClick(screen.getByRole('button', { name: /folder/ }));
    await waitFor(() => expect(api.fetchTree).toHaveBeenCalledTimes(3));
  });

  it('does not open an item that is being deleted', async () => {
    vi.mocked(api.deleteNode).mockReturnValue(deferred().promise);
    await openTreemap();

    deleteTile(/folder/);
    fireEvent.doubleClick(screen.getByRole('button', { name: /folder/ }));
    expect(api.fetchNode).toHaveBeenCalledTimes(1);
  });

  it('puts a failed item back and says why', async () => {
    const pending = deferred();
    vi.mocked(api.deleteNode).mockReturnValueOnce(pending.promise);
    await openTreemap();

    deleteTile(/file\.txt/);
    expect(screen.getByRole('button', { name: /file\.txt/ }).getAttribute('aria-busy')).toBe('true');

    pending.reject(new Error('permission denied'));
    expect(await screen.findByText('Could not delete file.txt: permission denied')).toBeTruthy();
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /file\.txt/ }).getAttribute('aria-busy')).toBeNull(),
    );
  });

  it('does not delete an item twice', async () => {
    vi.mocked(api.deleteNode).mockReturnValue(deferred().promise);
    await openTreemap();

    deleteTile(/folder/);
    // the nested file is inside the folder being deleted
    fireEvent.click(screen.getByRole('button', { name: /nested\.bin/ }));
    fireEvent.keyDown(window, { code: 'KeyD' });
    deleteTile(/folder/);

    expect(api.deleteNode).toHaveBeenCalledTimes(1);
  });

  it('blocks treemap delete shortcut while the help modal is open', async () => {
    await openTreemap();

    fireEvent.click(screen.getByRole('button', { name: /file\.txt/ }));
    fireEvent.keyDown(window, { key: '?' });
    expect(screen.getByRole('dialog')).toBeTruthy();

    fireEvent.keyDown(window, { code: 'KeyD' });
    expect(api.deleteNode).not.toHaveBeenCalled();
    expect(screen.queryByText(/Delete file\.txt/i)).toBeNull();
  });
});
