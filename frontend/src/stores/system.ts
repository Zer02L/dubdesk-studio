import { defineStore } from 'pinia';
import { ref } from 'vue';
import { apiClient, type SystemHealth } from '../api/client';

export const useSystemStore = defineStore('system', () => {
  const health = ref<SystemHealth | null>(null);
  const loading = ref(false);
  const error = ref('');

  async function refresh(): Promise<void> {
    loading.value = true;
    error.value = '';
    try {
      const { data, error: apiErr } = await apiClient.GET('/api/system/health');
      if (apiErr || !data) {
        error.value = 'Не удалось получить диагностику хаба';
        return;
      }
      health.value = {
        ...data,
        lan_urls: data.lan_urls || [],
        ai_worker: {
          ...data.ai_worker,
          models: data.ai_worker.models || [],
        },
      };
    } catch (e) {
      error.value = e instanceof Error ? e.message : 'Ошибка соединения с хабом';
    } finally {
      loading.value = false;
    }
  }

  async function configureFFmpeg(payload: {
    ffmpeg_path?: string;
    ffprobe_path?: string;
    rescan?: boolean;
  }): Promise<SystemHealth['ffmpeg']> {
    const { data, error: apiErr } = await apiClient.POST('/api/system/ffmpeg/configure', {
      body: payload,
    });
    if (apiErr || !data) {
      throw new Error('Не удалось обновить конфигурацию FFmpeg');
    }
    if (health.value) {
      health.value = {
        ...health.value,
        ffmpeg: data,
      };
    } else {
      await refresh();
    }
    return data;
  }

  return { health, loading, error, refresh, configureFFmpeg };
});
