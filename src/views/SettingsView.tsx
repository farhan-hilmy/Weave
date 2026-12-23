import React, { useEffect, useState } from 'react';
import { Check, LogOut, Moon, RotateCcw, Sun } from 'lucide-react';
import type { Project, ProjectIcon, ThemeMode, Workspace } from '../types';
import { PROJECT_ICONS } from '../utils/format';
import { ProjectIconGlyph } from '../components/ProjectIconGlyph';
import { ConfirmDialog } from '../components/ConfirmDialog';

interface SettingsViewProps {
  workspace: Workspace | null;
  project?: Project | null;
  theme: ThemeMode;
  onToggleTheme: () => void;
  onRenameWorkspace: (workspaceId: string, name: string) => Promise<void>;
  onResetDemo: () => Promise<void>;
  onUpdateProject?: (
    projectId: string,
    payload: {
      name: string;
      description: string;
      summary: string;
      icon: ProjectIcon;
      tags: string[];
    }
  ) => Promise<void>;
  onArchiveProject?: (project: Project) => Promise<void>;
  onDeleteProject?: (projectId: string) => Promise<void>;
}

export const SettingsView: React.FC<SettingsViewProps> = ({
  workspace,
  project,
  theme,
  onToggleTheme,
  onRenameWorkspace,
  onResetDemo,
  onUpdateProject,
  onArchiveProject,
  onDeleteProject,
}) => {
  const [wsName, setWsName] = useState(workspace?.name ?? '');
  const [wsSaved, setWsSaved] = useState(false);

  const [projName, setProjName] = useState(project?.name ?? '');
  const [projDesc, setProjDesc] = useState(project?.description ?? '');
  const [projSummary, setProjSummary] = useState(project?.summary ?? '');
  const [projIcon, setProjIcon] = useState<ProjectIcon>(project?.icon ?? 'layers');
  const [projTags, setProjTags] = useState(project?.tags.join(', ') ?? '');
  const [projSaved, setProjSaved] = useState(false);

  const [confirmReset, setConfirmReset] = useState(false);
  const [confirmDeleteProj, setConfirmDeleteProj] = useState(false);
  const [passwordEnabled, setPasswordEnabled] = useState(false);

  useEffect(() => {
    // Show "Log out" only when the server has a login (WEAVE_APP_PASSWORD).
    fetch('/api/session')
      .then((res) => (res.ok ? res.json() : null))
      .then((info) => setPasswordEnabled(Boolean(info?.passwordEnabled)))
      .catch(() => setPasswordEnabled(false));
  }, []);

  useEffect(() => {
    setWsName(workspace?.name ?? '');
  }, [workspace]);

  useEffect(() => {
    if (project) {
      setProjName(project.name);
      setProjDesc(project.description);
      setProjSummary(project.summary);
      setProjIcon(project.icon);
      setProjTags(project.tags.join(', '));
    }
  }, [project]);

  const handleSaveWorkspace = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!workspace || !wsName.trim()) return;
    await onRenameWorkspace(workspace.id, wsName.trim());
    setWsSaved(true);
    setTimeout(() => setWsSaved(false), 1800);
  };

  const handleSaveProject = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!project || !onUpdateProject || !projName.trim()) return;
    await onUpdateProject(project.id, {
      name: projName.trim(),
      description: projDesc.trim(),
      summary: projSummary.trim(),
      icon: projIcon,
      tags: projTags
        .split(',')
        .map((t) => t.trim().toLowerCase())
        .filter(Boolean),
    });
    setProjSaved(true);
    setTimeout(() => setProjSaved(false), 1800);
  };

  if (project) {
    return (
      <div className="max-w-2xl space-y-6">
        <div>
          <h2 className="text-lg font-semibold text-neutral-900 dark:text-neutral-100">
            Project Settings
          </h2>
          <p className="mt-0.5 text-xs text-neutral-500 dark:text-neutral-400">
            Configure identity, summary context exposed to AI clients, and project lifecycle.
          </p>
        </div>

        <form
          onSubmit={handleSaveProject}
          className="space-y-4 rounded-lg border border-neutral-200 bg-white p-5 dark:border-[#232631] dark:bg-[#12141A]"
        >
          <div>
            <label className="block text-xs font-medium text-neutral-700 dark:text-neutral-300">
              Project Name
            </label>
            <input
              type="text"
              value={projName}
              onChange={(e) => setProjName(e.target.value)}
              className="mt-1.5 w-full rounded-md border border-neutral-200 bg-white px-3 py-2 text-sm text-neutral-900 focus:border-[#5E6AD2] focus:outline-none dark:border-[#232631] dark:bg-[#0B0C0F] dark:text-neutral-100"
            />
          </div>

          <div>
            <label className="block text-xs font-medium text-neutral-700 dark:text-neutral-300">
              Icon
            </label>
            <div className="mt-1.5 flex flex-wrap gap-2">
              {PROJECT_ICONS.map((ic) => (
                <button
                  key={ic}
                  type="button"
                  onClick={() => setProjIcon(ic)}
                  className={`flex h-9 w-9 items-center justify-center rounded-md border transition-colors ${
                    projIcon === ic
                      ? 'border-[#5E6AD2] bg-[#5E6AD2]/15 text-[#5E6AD2] dark:text-[#818CF8]'
                      : 'border-neutral-200 bg-white text-neutral-500 dark:border-[#232631] dark:bg-[#0B0C0F] dark:text-neutral-400'
                  }`}
                >
                  <ProjectIconGlyph icon={ic} className="h-4 w-4" />
                </button>
              ))}
            </div>
          </div>

          <div>
            <label className="block text-xs font-medium text-neutral-700 dark:text-neutral-300">
              Description
            </label>
            <textarea
              rows={2}
              value={projDesc}
              onChange={(e) => setProjDesc(e.target.value)}
              className="mt-1.5 w-full rounded-md border border-neutral-200 bg-white px-3 py-2 text-sm text-neutral-900 focus:border-[#5E6AD2] focus:outline-none dark:border-[#232631] dark:bg-[#0B0C0F] dark:text-neutral-100"
            />
          </div>

          <div>
            <label className="block text-xs font-medium text-neutral-700 dark:text-neutral-300">
              Project Context Summary
            </label>
            <textarea
              rows={3}
              value={projSummary}
              onChange={(e) => setProjSummary(e.target.value)}
              className="mt-1.5 w-full rounded-md border border-neutral-200 bg-white px-3 py-2 text-sm text-neutral-900 focus:border-[#5E6AD2] focus:outline-none dark:border-[#232631] dark:bg-[#0B0C0F] dark:text-neutral-100"
            />
          </div>

          <div>
            <label className="block text-xs font-medium text-neutral-700 dark:text-neutral-300">
              Tags
            </label>
            <input
              type="text"
              value={projTags}
              onChange={(e) => setProjTags(e.target.value)}
              className="mt-1.5 w-full rounded-md border border-neutral-200 bg-white px-3 py-2 text-xs text-neutral-900 focus:border-[#5E6AD2] focus:outline-none dark:border-[#232631] dark:bg-[#0B0C0F] dark:text-neutral-100"
            />
          </div>

          <div className="flex items-center justify-end gap-3 pt-2">
            {projSaved && (
              <span className="inline-flex items-center gap-1 text-xs text-emerald-600 dark:text-emerald-400">
                <Check className="h-3.5 w-3.5" />
                Saved
              </span>
            )}
            <button
              type="submit"
              className="rounded-md bg-[#5E6AD2] px-4 py-2 text-xs font-medium text-white hover:bg-[#4F5BC2]"
            >
              Save Project Settings
            </button>
          </div>
        </form>

        <div className="rounded-lg border border-red-200 bg-white p-5 dark:border-red-900/40 dark:bg-[#12141A]">
          <h3 className="text-sm font-semibold text-neutral-900 dark:text-neutral-100">
            Lifecycle Actions
          </h3>
          <p className="mt-1 text-xs text-neutral-500 dark:text-neutral-400">
            Archive this project to hide it from active navigation, or permanently delete all
            associated knowledge and sources.
          </p>
          <div className="mt-4 flex flex-wrap gap-2.5">
            {onArchiveProject && (
              <button
                type="button"
                onClick={() => onArchiveProject(project)}
                className="rounded-md border border-neutral-200 px-3.5 py-2 text-xs font-medium text-neutral-700 hover:bg-neutral-50 dark:border-[#232631] dark:text-neutral-200 dark:hover:bg-[#1B1F2A]"
              >
                {project.status === 'archived' ? 'Restore Project' : 'Archive Project'}
              </button>
            )}
            {onDeleteProject && (
              <button
                type="button"
                onClick={() => setConfirmDeleteProj(true)}
                className="rounded-md bg-red-600 px-3.5 py-2 text-xs font-medium text-white hover:bg-red-700"
              >
                Delete Project
              </button>
            )}
          </div>
        </div>

        <ConfirmDialog
          open={confirmDeleteProj}
          title={`Delete "${project.name}" permanently?`}
          description="All sources, knowledge items, proposals, and version history in this project will be permanently removed."
          confirmLabel="Delete Project"
          destructive
          onCancel={() => setConfirmDeleteProj(false)}
          onConfirm={async () => {
            if (onDeleteProject) await onDeleteProject(project.id);
            setConfirmDeleteProj(false);
          }}
        />
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-3xl px-6 py-8 space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-neutral-900 dark:text-neutral-100">
          Workspace Settings
        </h1>
        <p className="mt-1 text-sm text-neutral-500 dark:text-neutral-400">
          Manage workspace identity, appearance, and demo environment state.
        </p>
      </div>

      <form
        onSubmit={handleSaveWorkspace}
        className="space-y-4 rounded-lg border border-neutral-200 bg-white p-5 dark:border-[#232631] dark:bg-[#12141A]"
      >
        <div>
          <label className="block text-xs font-medium text-neutral-700 dark:text-neutral-300">
            Workspace Name
          </label>
          <input
            type="text"
            value={wsName}
            onChange={(e) => setWsName(e.target.value)}
            className="mt-1.5 w-full max-w-md rounded-md border border-neutral-200 bg-white px-3 py-2 text-sm text-neutral-900 focus:border-[#5E6AD2] focus:outline-none dark:border-[#232631] dark:bg-[#0B0C0F] dark:text-neutral-100"
          />
        </div>
        <div className="flex items-center gap-3">
          <button
            type="submit"
            className="rounded-md bg-[#5E6AD2] px-4 py-2 text-xs font-medium text-white hover:bg-[#4F5BC2]"
          >
            Save Workspace
          </button>
          {wsSaved && (
            <span className="inline-flex items-center gap-1 text-xs text-emerald-600 dark:text-emerald-400">
              <Check className="h-3.5 w-3.5" />
              Saved
            </span>
          )}
        </div>
      </form>

      <div className="flex items-center justify-between rounded-lg border border-neutral-200 bg-white p-5 dark:border-[#232631] dark:bg-[#12141A]">
        <div>
          <div className="text-sm font-medium text-neutral-900 dark:text-neutral-100">
            Interface Theme
          </div>
          <div className="mt-0.5 text-xs text-neutral-500 dark:text-neutral-400">
            Dark-first editorial charcoal palette with optional high-contrast light mode.
          </div>
        </div>
        <button
          type="button"
          onClick={onToggleTheme}
          className="inline-flex items-center gap-2 rounded-md border border-neutral-200 bg-white px-3.5 py-2 text-xs font-medium text-neutral-700 hover:bg-neutral-50 dark:border-[#232631] dark:bg-[#181B22] dark:text-neutral-200 dark:hover:bg-[#1F232C] whitespace-nowrap shrink-0"
        >
          {theme === 'dark' ? (
            <>
              <Sun className="h-3.5 w-3.5" />
              <span>Switch to Light</span>
            </>
          ) : (
            <>
              <Moon className="h-3.5 w-3.5" />
              <span>Switch to Dark</span>
            </>
          )}
        </button>
      </div>

      <div className="flex items-center justify-between rounded-lg border border-neutral-200 bg-white p-5 dark:border-[#232631] dark:bg-[#12141A]">
        <div>
          <div className="text-sm font-medium text-neutral-900 dark:text-neutral-100">
            Restore Sample Workspace Data
          </div>
          <div className="mt-0.5 text-xs text-neutral-500 dark:text-neutral-400">
            Reset projects, sources, knowledge items, and review queue to the initial demo
            dataset.
          </div>
        </div>
        <button
          type="button"
          onClick={() => setConfirmReset(true)}
          className="inline-flex items-center gap-1.5 rounded-md border border-neutral-200 bg-white px-3.5 py-2 text-xs font-medium text-neutral-700 hover:bg-neutral-50 dark:border-[#232631] dark:bg-[#181B22] dark:text-neutral-200 dark:hover:bg-[#1F232C] whitespace-nowrap shrink-0"
        >
          <RotateCcw className="h-3.5 w-3.5" />
          <span>Reset Demo Data</span>
        </button>
      </div>

      {passwordEnabled && (
        <div className="flex items-center justify-between rounded-lg border border-neutral-200 bg-white p-5 dark:border-[#232631] dark:bg-[#12141A]">
          <div>
            <div className="text-sm font-medium text-neutral-900 dark:text-neutral-100">Sign Out</div>
            <div className="mt-0.5 text-xs text-neutral-500 dark:text-neutral-400">
              End your session on this browser. You will need the password to open Weave again.
            </div>
          </div>
          <form method="post" action="/logout" className="shrink-0">
            <button
              type="submit"
              className="inline-flex items-center gap-1.5 rounded-md border border-neutral-200 bg-white px-3.5 py-2 text-xs font-medium text-neutral-700 hover:bg-neutral-50 dark:border-[#232631] dark:bg-[#181B22] dark:text-neutral-200 dark:hover:bg-[#1F232C] whitespace-nowrap"
            >
              <LogOut className="h-3.5 w-3.5" />
              <span>Log Out</span>
            </button>
          </form>
        </div>
      )}

      <ConfirmDialog
        open={confirmReset}
        title="Restore initial demo dataset?"
        description="This replaces your current local changes with the initial Weave example projects, sources, and proposals."
        confirmLabel="Reset Data"
        destructive
        onCancel={() => setConfirmReset(false)}
        onConfirm={async () => {
          await onResetDemo();
          setConfirmReset(false);
        }}
      />
    </div>
  );
};
