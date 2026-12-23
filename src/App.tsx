import React, { useCallback, useEffect, useState } from 'react';
import { Menu, Search } from 'lucide-react';
import type {
  ActivityLog,
  Integration,
  IntegrationPermission,
  IntegrationType,
  KnowledgeItem,
  KnowledgeProposal,
  KnowledgeType,
  KnowledgeVersion,
  Project,
  ProjectIcon,
  Source,
  SourceType,
  ThemeMode,
  VerificationLevel,
  Workspace,
} from './types';
import { Sidebar, type MainNavSection } from './components/Sidebar';
import { BrandMark } from './components/BrandMark';
import { ProjectModal } from './components/ProjectModal';
import { CommandSearchModal } from './components/CommandSearchModal';
import { OverviewView } from './views/OverviewView';
import { ProjectsView } from './views/ProjectsView';
import { KnowledgeExplorerView } from './views/KnowledgeExplorerView';
import { SourcesView } from './views/SourcesView';
import { IntegrationsView } from './views/IntegrationsView';
import { SettingsView } from './views/SettingsView';
import {
  ProjectWorkspaceView,
  type ProjectSubTab,
} from './views/ProjectWorkspaceView';

interface WorkspaceState {
  workspaces: Workspace[];
  activeWorkspace: Workspace | null;
  projects: Project[];
  sources: Source[];
  knowledgeItems: KnowledgeItem[];
  proposals: KnowledgeProposal[];
  versions: KnowledgeVersion[];
  integrations: Integration[];
  activities: ActivityLog[];
}

async function apiJson<T>(url: string, options?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    ...options,
    headers: {
      'Content-Type': 'application/json',
      ...(options?.headers ?? {}),
    },
  });
  const data = await res.json();
  if (res.status === 401 && data?.loginRequired) {
    // Session ended: sign in again, then come back to this page.
    window.location.href = `/login?next=${encodeURIComponent(window.location.pathname + window.location.search)}`;
    throw new Error('Login required');
  }
  if (!res.ok) {
    throw new Error(data?.error || `Request failed (${res.status})`);
  }
  return data as T;
}

export default function App() {
  const [theme, setTheme] = useState<ThemeMode>(() => {
    if (typeof window !== 'undefined') {
      const saved = window.localStorage.getItem('weave_theme');
      if (saved === 'light' || saved === 'dark') return saved;
    }
    return 'dark';
  });

  const [state, setState] = useState<WorkspaceState | null>(null);
  const [selectedWorkspaceId, setSelectedWorkspaceId] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);

  const [activeSection, setActiveSection] = useState<MainNavSection>('overview');
  const [activeProjectId, setActiveProjectId] = useState<string | null>(null);
  const [projectTab, setProjectTab] = useState<ProjectSubTab>('overview');
  const [selectedKnowledgeId, setSelectedKnowledgeId] = useState<string | null>(null);
  const [selectedSourceId, setSelectedSourceId] = useState<string | null>(null);

  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [projectModalOpen, setProjectModalOpen] = useState(false);
  const [editingProject, setEditingProject] = useState<Project | null>(null);
  const [searchOpen, setSearchOpen] = useState(false);

  // Sync theme to documentElement
  useEffect(() => {
    const root = document.documentElement;
    if (theme === 'dark') {
      root.classList.add('dark');
    } else {
      root.classList.remove('dark');
    }
    window.localStorage.setItem('weave_theme', theme);
  }, [theme]);

  // Global Cmd+K / Ctrl+K search
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setSearchOpen((prev) => !prev);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const fetchState = useCallback(async (wsId?: string | null) => {
    try {
      setLoadError(null);
      const query = wsId ? `?workspaceId=${encodeURIComponent(wsId)}` : '';
      const data = await apiJson<WorkspaceState>(`/api/state${query}`);
      setState(data);
      if (data.activeWorkspace && !wsId) {
        setSelectedWorkspaceId(data.activeWorkspace.id);
      }
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : 'Failed to load workspace');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchState(selectedWorkspaceId);
  }, [fetchState, selectedWorkspaceId]);

  const activeProject =
    state?.projects.find((p) => p.id === activeProjectId) ?? null;

  const handleSelectSection = (section: MainNavSection) => {
    setActiveProjectId(null);
    setActiveSection(section);
    setSelectedKnowledgeId(null);
    setSelectedSourceId(null);
  };

  const handleSelectProject = (
    projectId: string,
    subTab: ProjectSubTab = 'overview'
  ) => {
    setActiveProjectId(projectId);
    setProjectTab(subTab);
    setSelectedKnowledgeId(null);
    setSelectedSourceId(null);
  };

  const handleCreateWorkspace = async (name: string) => {
    const ws = await apiJson<Workspace>('/api/workspaces', {
      method: 'POST',
      body: JSON.stringify({ name }),
    });
    setActiveProjectId(null);
    setActiveSection('overview');
    setSelectedWorkspaceId(ws.id);
  };

  const handleRenameWorkspace = async (workspaceId: string, name: string) => {
    await apiJson(`/api/workspaces/${workspaceId}`, {
      method: 'PATCH',
      body: JSON.stringify({ name }),
    });
    await fetchState(selectedWorkspaceId);
  };

  const handleResetDemo = async () => {
    const res = await apiJson<{ workspaceId: string }>('/api/demo/reset', {
      method: 'POST',
    });
    setActiveProjectId(null);
    setActiveSection('overview');
    setSelectedWorkspaceId(res.workspaceId);
    await fetchState(res.workspaceId);
  };

  const handleSaveProjectModal = async (payload: {
    name: string;
    description: string;
    summary: string;
    icon: ProjectIcon;
    tags: string[];
  }) => {
    if (editingProject) {
      await apiJson(`/api/projects/${editingProject.id}`, {
        method: 'PATCH',
        body: JSON.stringify(payload),
      });
      await fetchState(selectedWorkspaceId);
      return;
    }
    if (!state?.activeWorkspace) return;
    const created = await apiJson<Project>('/api/projects', {
      method: 'POST',
      body: JSON.stringify({
        workspaceId: state.activeWorkspace.id,
        ...payload,
      }),
    });
    await fetchState(selectedWorkspaceId);
    handleSelectProject(created.id, 'overview');
  };

  const handleUpdateProject = async (
    projectId: string,
    payload: {
      name: string;
      description: string;
      summary: string;
      icon: ProjectIcon;
      tags: string[];
    }
  ) => {
    await apiJson(`/api/projects/${projectId}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    });
    await fetchState(selectedWorkspaceId);
  };

  const handleArchiveProject = async (project: Project) => {
    await apiJson(`/api/projects/${project.id}`, {
      method: 'PATCH',
      body: JSON.stringify({
        status: project.status === 'archived' ? 'active' : 'archived',
      }),
    });
    await fetchState(selectedWorkspaceId);
  };

  const handleDeleteProject = async (projectId: string) => {
    await apiJson(`/api/projects/${projectId}`, { method: 'DELETE' });
    if (activeProjectId === projectId) {
      setActiveProjectId(null);
      setActiveSection('projects');
    }
    await fetchState(selectedWorkspaceId);
  };

  const handleCreateKnowledge = async (
    projectId: string,
    payload: {
      title: string;
      content: string;
      knowledgeType: KnowledgeType;
      verificationStatus: VerificationLevel;
      tags: string[];
    }
  ) => {
    const created = await apiJson<KnowledgeItem>(
      `/api/projects/${projectId}/knowledge`,
      {
        method: 'POST',
        body: JSON.stringify(payload),
      }
    );
    await fetchState(selectedWorkspaceId);
    return created;
  };

  const handleUpdateKnowledge = async (
    id: string,
    payload: {
      title?: string;
      content?: string;
      knowledgeType?: KnowledgeType;
      verificationStatus?: VerificationLevel;
      status?: 'active' | 'archived';
      tags?: string[];
      changeDescription?: string;
    }
  ) => {
    const updated = await apiJson<KnowledgeItem>(`/api/knowledge/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    });
    await fetchState(selectedWorkspaceId);
    return updated;
  };

  const handleDeleteKnowledge = async (id: string) => {
    await apiJson(`/api/knowledge/${id}`, { method: 'DELETE' });
    await fetchState(selectedWorkspaceId);
  };

  const handleImportSource = async (
    projectId: string,
    payload: {
      title: string;
      sourceType: SourceType;
      originalContent: string;
      originalContentRef?: string;
      autoExtract: boolean;
    }
  ) => {
    const res = await apiJson<{
      source: Source;
      proposals: KnowledgeProposal[];
      extractionError?: string;
    }>(`/api/projects/${projectId}/sources`, {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    await fetchState(selectedWorkspaceId);
    return res;
  };

  const handleExtractSource = async (sourceId: string) => {
    const res = await apiJson<{ source: Source; proposals: KnowledgeProposal[] }>(
      `/api/sources/${sourceId}/extract`,
      { method: 'POST' }
    );
    await fetchState(selectedWorkspaceId);
    return res;
  };

  const handleDeleteSource = async (sourceId: string) => {
    await apiJson(`/api/sources/${sourceId}`, { method: 'DELETE' });
    await fetchState(selectedWorkspaceId);
  };

  const handleApproveProposal = async (
    proposalId: string,
    overrides?: {
      title: string;
      content: string;
      knowledgeType: KnowledgeType;
      tags: string[];
    }
  ) => {
    await apiJson(`/api/proposals/${proposalId}/approve`, {
      method: 'POST',
      body: JSON.stringify(overrides ?? {}),
    });
    await fetchState(selectedWorkspaceId);
  };

  const handleRejectProposal = async (proposalId: string) => {
    await apiJson(`/api/proposals/${proposalId}/reject`, {
      method: 'POST',
    });
    await fetchState(selectedWorkspaceId);
  };

  const handleCreateIntegration = async (payload: {
    workspaceId: string;
    name: string;
    clientLabel: string;
    integrationType: IntegrationType;
    projectPermissions: { projectId: string; access: 'read' | 'read_propose' }[];
    permissions: IntegrationPermission[];
  }) => {
    const created = await apiJson<Integration>('/api/integrations', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    await fetchState(selectedWorkspaceId);
    return created;
  };

  const handleRotateToken = async (id: string) => {
    await apiJson(`/api/integrations/${id}/rotate`, { method: 'POST' });
    await fetchState(selectedWorkspaceId);
  };

  const handleRevokeToken = async (id: string) => {
    await apiJson(`/api/integrations/${id}/revoke`, { method: 'POST' });
    await fetchState(selectedWorkspaceId);
  };

  const handleTestConnection = async (
    integration: Integration,
    projectId: string,
    mode: 'mcp_context' | 'mcp_propose' | 'rest_context',
    proposalDraft?: { title: string; content: string }
  ): Promise<string> => {
    try {
      if (mode === 'rest_context') {
        const res = await fetch(`/api/v1/projects/${projectId}/context`, {
          headers: { Authorization: `Bearer ${integration.tokenValue}` },
        });
        const data = await res.json();
        await fetchState(selectedWorkspaceId);
        return JSON.stringify(data, null, 2);
      }

      const rpcPayload =
        mode === 'mcp_propose'
          ? {
              jsonrpc: '2.0',
              id: Date.now(),
              method: 'tools/call',
              params: {
                name: 'propose_knowledge',
                arguments: {
                  projectId,
                  title: proposalDraft?.title || 'TLS 1.3 required for auth RPCs',
                  content:
                    proposalDraft?.content ||
                    'Service-to-service auth RPCs must require TLS 1.3.',
                  knowledgeType: 'requirement',
                  tags: ['security', 'mcp'],
                },
              },
            }
          : {
              jsonrpc: '2.0',
              id: Date.now(),
              method: 'tools/call',
              params: {
                name: 'get_project_context',
                arguments: { projectId },
              },
            };

      const res = await fetch('/api/mcp', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${integration.tokenValue}`,
        },
        body: JSON.stringify(rpcPayload),
      });
      const data = await res.json();
      await fetchState(selectedWorkspaceId);
      return JSON.stringify(data, null, 2);
    } catch (err) {
      return JSON.stringify(
        { error: err instanceof Error ? err.message : 'Request failed' },
        null,
        2
      );
    }
  };

  const handleInspectSource = (source: Source) => {
    setActiveProjectId(source.projectId);
    setProjectTab('sources');
    setSelectedSourceId(source.id);
  };

  const handleInspectKnowledge = (item: KnowledgeItem) => {
    setActiveProjectId(item.projectId);
    setProjectTab('knowledge');
    setSelectedKnowledgeId(item.id);
  };

  if (loading && !state) {
    return (
      <div className="flex min-h-screen bg-[#FAFAFB] dark:bg-[#0B0C0F]">
        <div className="hidden w-64 border-r border-neutral-200 bg-[#F5F6F8] p-4 lg:block dark:border-[#1E212B] dark:bg-[#0E1015]">
          <div className="h-6 w-28 animate-pulse rounded bg-neutral-200 dark:bg-[#1B1E28]" />
          <div className="mt-6 space-y-2.5">
            {Array.from({ length: 6 }).map((_, i) => (
              <div
                key={i}
                className="h-8 animate-pulse rounded bg-neutral-200/70 dark:bg-[#161922]"
              />
            ))}
          </div>
        </div>
        <div className="flex-1 p-8 space-y-6">
          <div className="h-8 w-56 animate-pulse rounded bg-neutral-200 dark:bg-[#161922]" />
          <div className="grid grid-cols-4 gap-4">
            {Array.from({ length: 4 }).map((_, i) => (
              <div
                key={i}
                className="h-20 animate-pulse rounded-lg bg-neutral-200/70 dark:bg-[#12141A]"
              />
            ))}
          </div>
        </div>
      </div>
    );
  }

  if (loadError && !state) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-[#FAFAFB] p-6 dark:bg-[#0B0C0F]">
        <div className="max-w-md rounded-lg border border-neutral-200 bg-white p-6 text-center dark:border-[#232631] dark:bg-[#12141A]">
          <h1 className="text-base font-semibold text-neutral-900 dark:text-neutral-100">
            Unable to connect to Weave server
          </h1>
          <p className="mt-1.5 text-xs text-neutral-500 dark:text-neutral-400">
            {loadError}
          </p>
          <button
            type="button"
            onClick={() => fetchState(selectedWorkspaceId)}
            className="mt-4 rounded-md bg-[#5E6AD2] px-4 py-2 text-xs font-medium text-white hover:bg-[#4F5BC2]"
          >
            Retry
          </button>
        </div>
      </div>
    );
  }

  const workspaces = state?.workspaces ?? [];
  const activeWorkspace = state?.activeWorkspace ?? null;
  const projects = state?.projects ?? [];
  const sources = state?.sources ?? [];
  const knowledgeItems = state?.knowledgeItems ?? [];
  const proposals = state?.proposals ?? [];
  const versions = state?.versions ?? [];
  const integrations = state?.integrations ?? [];
  const activities = state?.activities ?? [];

  return (
    <div className="flex min-h-screen bg-[#FAFAFB] text-[#111827] dark:bg-[#0B0C0F] dark:text-[#F3F4F6]">
      <Sidebar
        workspaces={workspaces}
        activeWorkspace={activeWorkspace}
        projects={projects}
        proposals={proposals}
        activeSection={activeSection}
        activeProjectId={activeProjectId}
        theme={theme}
        mobileOpen={mobileMenuOpen}
        onCloseMobile={() => setMobileMenuOpen(false)}
        onToggleTheme={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
        onSelectWorkspace={(id) => {
          setActiveProjectId(null);
          setActiveSection('overview');
          setSelectedWorkspaceId(id);
        }}
        onCreateWorkspace={handleCreateWorkspace}
        onSelectSection={handleSelectSection}
        onSelectProject={(id) => handleSelectProject(id, 'overview')}
        onOpenCreateProject={() => {
          setEditingProject(null);
          setProjectModalOpen(true);
        }}
        onOpenSearch={() => setSearchOpen(true)}
      />

      <div className="flex min-w-0 flex-1 flex-col">
        {/* Mobile Header (compact single bar) */}
        <header className="flex h-12 items-center justify-between border-b border-neutral-200 bg-white px-4 lg:hidden dark:border-[#1E212B] dark:bg-[#0E1015]">
          <div className="flex items-center gap-3">
            <button
              type="button"
              onClick={() => setMobileMenuOpen(true)}
              className="rounded-md p-1.5 text-neutral-600 hover:bg-neutral-100 dark:text-neutral-300 dark:hover:bg-[#1B1E28]"
              aria-label="Open navigation"
            >
              <Menu className="h-4 w-4" />
            </button>
            <div className="flex items-center gap-2">
              <BrandMark className="h-4 w-4 text-neutral-900 dark:text-neutral-100" />
              <span className="text-sm font-semibold">Weave</span>
            </div>
          </div>
          <button
            type="button"
            onClick={() => setSearchOpen(true)}
            className="rounded-md p-1.5 text-neutral-500 hover:bg-neutral-100 dark:text-neutral-400 dark:hover:bg-[#1B1E28]"
            aria-label="Search workspace"
          >
            <Search className="h-4 w-4" />
          </button>
        </header>

        <main className="flex-1 overflow-y-auto">
          {activeProject ? (
            <ProjectWorkspaceView
              workspace={activeWorkspace}
              project={activeProject}
              projects={projects}
              activeTab={projectTab}
              onTabChange={setProjectTab}
              onBackToProjects={() => handleSelectSection('projects')}
              knowledgeItems={knowledgeItems}
              versions={versions}
              sources={sources}
              proposals={proposals}
              integrations={integrations}
              activities={activities}
              theme={theme}
              selectedKnowledgeId={selectedKnowledgeId}
              selectedSourceId={selectedSourceId}
              onToggleTheme={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
              onCreateKnowledge={handleCreateKnowledge}
              onUpdateKnowledge={handleUpdateKnowledge}
              onDeleteKnowledge={handleDeleteKnowledge}
              onImportSource={handleImportSource}
              onExtractSource={handleExtractSource}
              onDeleteSource={handleDeleteSource}
              onApproveProposal={handleApproveProposal}
              onRejectProposal={handleRejectProposal}
              onCreateIntegration={handleCreateIntegration}
              onRotateToken={handleRotateToken}
              onRevokeToken={handleRevokeToken}
              onTestConnection={handleTestConnection}
              onUpdateProject={handleUpdateProject}
              onArchiveProject={handleArchiveProject}
              onDeleteProject={handleDeleteProject}
              onInspectSource={handleInspectSource}
              onInspectKnowledge={handleInspectKnowledge}
            />
          ) : activeSection === 'overview' ? (
            <OverviewView
              workspace={activeWorkspace}
              projects={projects}
              knowledgeItems={knowledgeItems}
              sources={sources}
              integrations={integrations}
              proposals={proposals}
              onCreateProject={() => {
                setEditingProject(null);
                setProjectModalOpen(true);
              }}
              onSelectProject={handleSelectProject}
              onNavigateSection={handleSelectSection}
            />
          ) : activeSection === 'projects' ? (
            <ProjectsView
              projects={projects}
              knowledgeItems={knowledgeItems}
              sources={sources}
              proposals={proposals}
              onCreateProject={() => {
                setEditingProject(null);
                setProjectModalOpen(true);
              }}
              onEditProject={(proj) => {
                setEditingProject(proj);
                setProjectModalOpen(true);
              }}
              onArchiveProject={handleArchiveProject}
              onDeleteProject={handleDeleteProject}
              onSelectProject={(id) => handleSelectProject(id, 'overview')}
            />
          ) : activeSection === 'knowledge' ? (
            <div className="mx-auto max-w-6xl px-6 py-8">
              <KnowledgeExplorerView
                projects={projects}
                knowledgeItems={knowledgeItems}
                versions={versions}
                sources={sources}
                initialSelectedItemId={selectedKnowledgeId}
                onCreateKnowledge={handleCreateKnowledge}
                onUpdateKnowledge={handleUpdateKnowledge}
                onDeleteKnowledge={handleDeleteKnowledge}
                onInspectSource={handleInspectSource}
              />
            </div>
          ) : activeSection === 'sources' ? (
            <div className="mx-auto max-w-6xl px-6 py-8">
              <SourcesView
                projects={projects}
                sources={sources}
                proposals={proposals}
                knowledgeItems={knowledgeItems}
                initialSelectedSourceId={selectedSourceId}
                onImportSource={handleImportSource}
                onExtractSource={handleExtractSource}
                onDeleteSource={handleDeleteSource}
                onNavigateReviewQueue={(pid) => handleSelectProject(pid, 'review')}
              />
            </div>
          ) : activeSection === 'integrations' ? (
            <div className="mx-auto max-w-6xl px-6 py-8">
              {activeWorkspace && (
                <IntegrationsView
                  workspaceId={activeWorkspace.id}
                  projects={projects}
                  integrations={integrations}
                  onCreateIntegration={handleCreateIntegration}
                  onRotateToken={handleRotateToken}
                  onRevokeToken={handleRevokeToken}
                  onTestConnection={handleTestConnection}
                />
              )}
            </div>
          ) : (
            <SettingsView
              workspace={activeWorkspace}
              theme={theme}
              onToggleTheme={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
              onRenameWorkspace={handleRenameWorkspace}
              onResetDemo={handleResetDemo}
            />
          )}
        </main>
      </div>

      <ProjectModal
        open={projectModalOpen}
        initialProject={editingProject}
        onClose={() => {
          setProjectModalOpen(false);
          setEditingProject(null);
        }}
        onSubmit={handleSaveProjectModal}
      />

      <CommandSearchModal
        open={searchOpen}
        onClose={() => setSearchOpen(false)}
        projects={projects}
        knowledgeItems={knowledgeItems}
        sources={sources}
        onSelectProject={(id) => handleSelectProject(id, 'overview')}
        onSelectKnowledge={handleInspectKnowledge}
        onSelectSource={handleInspectSource}
      />
    </div>
  );
}
