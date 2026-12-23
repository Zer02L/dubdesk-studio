import { defineStore } from 'pinia';
import { computed, markRaw, ref } from 'vue';
import {
  apiClient,
  normalizeSnapshot,
  normalizeWorkload,
  peaksUrl,
  type CharacterDTO,
  type ProjectDTO,
  type ProjectSnapshotDTO,
  type WorkloadReport,
} from '../api/client';
import { decodePeaksBinary, type PeakFile } from '../audio/peaks';
import { useProjectMutations } from './project/useProjectMutations';
import { useProjectVideo } from './project/useProjectVideo';

/** Character IDs that actually speak in the current episode's cues. */
export function episodeCharacterIds(snapshot?: ProjectSnapshotDTO | null): Set<string> {
  const ids = new Set<string>();
  for (const cue of snapshot?.cues || []) {
    if (cue.character_id) ids.add(cue.character_id);
  }
  return ids;
}

/** Cast scoped to the current episode — whole-title extras are excluded. */
export function charactersInCurrentEpisode(snapshot?: ProjectSnapshotDTO | null): CharacterDTO[] {
  const ids = episodeCharacterIds(snapshot);
  return (snapshot?.characters || []).filter((ch) => ids.has(ch.id));
}

/** Assignable cast for the current episode, falling back to all project characters when no cues are linked yet. */
export function effectiveCastCharacters(snapshot?: ProjectSnapshotDTO | null): CharacterDTO[] {
  const inEp = charactersInCurrentEpisode(snapshot);
  return inEp.length > 0 ? inEp : snapshot?.characters || [];
}

export const useProjectStore = defineStore('project', () => {
  const projectsList = ref<ProjectDTO[]>([]);
  const snapshot = ref<ProjectSnapshotDTO | null>(null);
  const workload = ref<WorkloadReport | null>(null);
  const peaksCache = ref<Record<string, PeakFile>>({});
  const selectedCueId = ref<string | null>(null);
  const loading = ref(false);
  const error = ref('');

  const projectId = computed(() => snapshot.value?.project.id || '');
  const video = useProjectVideo({ snapshot, projectId });

  const durationSec = computed(() => {
    if (video.mediaDurationSec.value > 0) return Math.max(0.1, video.mediaDurationSec.value);
    return Math.max(10, (snapshot.value?.project.duration_ms || 75000) / 1000);
  });

  function applySnapshot(data: ProjectSnapshotDTO): void {
    snapshot.value = data;
    if (selectedCueId.value && !data.cues.some((c) => c.id === selectedCueId.value)) {
      selectedCueId.value = null;
    }
  }

  async function fetchProjectsList(): Promise<void> {
    const { data } = await apiClient.GET('/api/projects');
    projectsList.value = data?.projects || [];
  }

  async function refreshWorkload(): Promise<void> {
    if (!projectId.value) return;
    const { data } = await apiClient.GET('/api/projects/{id}/casting/workload', {
      params: { path: { id: projectId.value } },
    });
    if (data) {
      workload.value = normalizeWorkload(data);
    }
  }

  const peaksInFlight = new Set<string>();

  async function loadAllPeaks(): Promise<void> {
    const snap = snapshot.value;
    if (!snap) return;
    const pid = snap.project.id;

    const pending: string[] = [];
    const seen = new Set<string>();
    for (const tr of snap.audio_tracks) {
      const rel = tr.peaks_rel_path;
      if (!rel || seen.has(rel) || peaksCache.value[rel]) continue;
      const key = `${pid}::${rel}`;
      if (peaksInFlight.has(key)) continue;
      seen.add(rel);
      peaksInFlight.add(key);
      pending.push(rel);
    }
    if (!pending.length) return;

    const loaded: Record<string, PeakFile> = {};
    let cursor = 0;
    const workers = Array.from({ length: Math.min(4, pending.length) }, async () => {
      while (cursor < pending.length) {
        const rel = pending[cursor++];
        const key = `${pid}::${rel}`;
        try {
          const res = await fetch(peaksUrl(pid, rel));
          if (!res.ok) continue;
          const buf = await res.arrayBuffer();
          loaded[rel] = markRaw(decodePeaksBinary(buf));
        } catch {
          // Ignore single peak load error
        } finally {
          peaksInFlight.delete(key);
        }
      }
    });

    await Promise.all(workers);
    if (Object.keys(loaded).length > 0 && snapshot.value?.project.id === pid) {
      peaksCache.value = {
        ...peaksCache.value,
        ...loaded,
      };
    }
  }

  async function openProject(id: string, opts?: { preserveVideo?: boolean }): Promise<void> {
    const isSameProject = snapshot.value?.project.id === id;
    if (!isSameProject) {
      mutations.setPreviewSubtitleStyle(null);
      mutations.resetSessionCueShift();
    }
    loading.value = true;
    error.value = '';
    try {
      const { data, error: apiErr } = await apiClient.GET('/api/projects/{id}', {
        params: { path: { id } },
      });
      if (apiErr || !data) {
        error.value = 'Не удалось загрузить проект';
        return;
      }
      applySnapshot(normalizeSnapshot(data));
      await refreshWorkload();
      void loadAllPeaks();
      if (!isSameProject || (!opts?.preserveVideo && !video.activeVideoUrl.value)) {
        video.resolveDefaultVideoSource();
      }
    } catch (e) {
      error.value = e instanceof Error ? e.message : 'Ошибка загрузки';
    } finally {
      loading.value = false;
    }
  }

  async function refreshProjectSnapshot(): Promise<void> {
    if (!projectId.value) return;
    await openProject(projectId.value, { preserveVideo: true });
  }

  async function createDemoProject(): Promise<void> {
    loading.value = true;
    error.value = '';
    try {
      const { data, error: apiErr } = await apiClient.POST('/api/projects/demo');
      if (apiErr || !data) {
        error.value = 'Не удалось создать демо-проект';
        return;
      }
      applySnapshot(normalizeSnapshot(data));
      await fetchProjectsList();
      await refreshWorkload();
    } finally {
      loading.value = false;
    }
  }

  async function ensureInitialProject(): Promise<void> {
    loading.value = true;
    error.value = '';
    try {
      await fetchProjectsList();
      if (projectsList.value.length > 0) {
        await openProject(projectsList.value[0].id);
      } else {
        await createDemoProject();
      }
    } catch (e) {
      error.value = e instanceof Error ? e.message : 'Ошибка инициализации студии';
    } finally {
      loading.value = false;
    }
  }

  async function createNewProject(titleRu: string, titleEn = ''): Promise<void> {
    const { data, error: apiErr } = await apiClient.POST('/api/projects', {
      body: { title_ru: titleRu, title_en: titleEn },
    });
    if (apiErr || !data) {
      throw new Error('Ошибка создания проекта');
    }
    applySnapshot(normalizeSnapshot(data));
    await fetchProjectsList();
    await refreshWorkload();
  }

  async function deleteProject(id: string): Promise<void> {
    const { error: apiErr } = await apiClient.DELETE('/api/projects/{id}', {
      params: { path: { id } },
    });
    if (apiErr) {
      throw new Error('Не удалось удалить проект');
    }
    await fetchProjectsList();
    if (projectId.value === id) {
      if (projectsList.value.length > 0) {
        await openProject(projectsList.value[0].id);
      } else {
        snapshot.value = null;
        workload.value = null;
        video.resetVideoState();
        selectedCueId.value = null;
      }
    }
  }

  const mutations = useProjectMutations({
    snapshot,
    projectId,
    selectedCueId,
    applySnapshot,
    refreshWorkload,
    refreshProjectSnapshot,
    openProject,
    fetchProjectsList,
  });

  return {
    projectsList,
    snapshot,
    workload,
    peaksCache,
    selectedCueId,
    loading,
    error,
    projectId,
    durationSec,
    ...video,
    ...mutations,
    fetchProjectsList,
    openProject,
    refreshProjectSnapshot,
    ensureInitialProject,
    createDemoProject,
    createNewProject,
    deleteProject,
    applySnapshot,
    refreshWorkload,
    loadAllPeaks,
  };
});
