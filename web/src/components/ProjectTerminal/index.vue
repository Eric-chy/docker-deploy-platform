<script setup lang="ts">
import { translate as tt } from "@/plugins/i18n";
import { message } from "@/utils/message";
import {
  getApiErrorMessage,
  listProjectContainers,
  type ProjectContainer
} from "@/api/deploy";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { onMounted, onUnmounted, ref, watch } from "vue";
import { getToken } from "@/utils/auth";

defineOptions({ name: "ProjectTerminal" });

const props = defineProps<{
  projectId: number;
  projectName: string;
}>();

const visible = defineModel<boolean>({ required: true });
const loading = ref(false);
const connected = ref(false);
const containers = ref<ProjectContainer[]>([]);
const selectedContainer = ref("");
const selectedShell = ref("/bin/sh");
const terminalHost = ref<HTMLDivElement>();
let terminal: Terminal | null = null;
let terminalFit: FitAddon | null = null;
let terminalSocket: WebSocket | null = null;

async function loadContainers() {
  loading.value = true;
  containers.value = [];
  selectedContainer.value = "";
  try {
    const result = await listProjectContainers(props.projectId);
    containers.value = result;
    selectedContainer.value = result[0]?.id ?? "";
  } catch (error) {
    message(getApiErrorMessage(error, tt("加载容器失败")), { type: "error" });
  } finally {
    loading.value = false;
  }
}

function disconnect() {
  terminalSocket?.close();
  terminalSocket = null;
  terminalFit?.dispose();
  terminalFit = null;
  terminal?.dispose();
  terminal = null;
  connected.value = false;
}

function sendResize() {
  if (
    !terminal ||
    !terminalFit ||
    !terminalSocket ||
    terminalSocket.readyState !== WebSocket.OPEN
  ) {
    return;
  }
  terminalFit.fit();
  terminalSocket.send(
    JSON.stringify({
      type: "resize",
      columns: terminal.cols,
      rows: terminal.rows
    })
  );
}

async function connect() {
  if (!selectedContainer.value || !terminalHost.value) {
    return;
  }
  const accessToken = getToken()?.accessToken;
  if (!accessToken) {
    return;
  }
  disconnect();
  terminal = new Terminal({
    cursorBlink: true,
    fontSize: 13,
    theme: { background: "#111827" }
  });
  terminalFit = new FitAddon();
  terminal.loadAddon(terminalFit);
  terminal.open(terminalHost.value);
  terminalFit.fit();

  const protocol = window.location.protocol === "https:" ? "wss" : "ws";
  const query = new URLSearchParams({
    container: selectedContainer.value,
    shell: selectedShell.value
  });
  terminalSocket = new WebSocket(
    `${protocol}://${window.location.host}/api/projects/${props.projectId}/terminal?${query}`
  );
  terminalSocket.binaryType = "arraybuffer";
  terminalSocket.onopen = () => {
    terminalSocket?.send(
      JSON.stringify({
        type: "auth",
        data: accessToken
      })
    );
  };
  terminalSocket.onmessage = event => {
    if (typeof event.data === "string") {
      try {
        const payload = JSON.parse(event.data) as {
          type?: string;
          data?: string;
        };
        if (payload.type === "ready") {
          connected.value = true;
          sendResize();
          terminal?.focus();
          return;
        }
        if (payload.type === "error") {
          terminal?.write(`\r\n${payload.data ?? ""}\r\n`);
          terminalSocket?.close();
          return;
        }
      } catch {
        terminal?.write(event.data);
        return;
      }
      terminal?.write(event.data);
      return;
    }
    terminal?.write(new Uint8Array(event.data));
  };
  terminalSocket.onclose = () => {
    connected.value = false;
    terminal?.write("\r\n[connection closed]\r\n");
  };
  terminal.onData(data => {
    if (connected.value && terminalSocket?.readyState === WebSocket.OPEN) {
      terminalSocket.send(JSON.stringify({ type: "input", data }));
    }
  });
}

watch(visible, value => {
  if (value) {
    void loadContainers();
  } else {
    disconnect();
  }
});

watch([selectedContainer, selectedShell], () => {
  disconnect();
});

onMounted(() => {
  window.addEventListener("resize", sendResize);
});

onUnmounted(() => {
  window.removeEventListener("resize", sendResize);
  disconnect();
});
</script>

<template>
  <el-dialog
    v-model="visible"
    :title="$tt('项目终端：{name}', { name: projectName })"
    width="900px"
  >
    <div class="mb-3 flex items-end gap-3">
      <el-select
        v-model="selectedContainer"
        class="w-72"
        :loading="loading"
        :placeholder="$tt('选择容器')"
      >
        <el-option
          v-for="container in containers"
          :key="container.id"
          :label="container.name"
          :value="container.id"
        />
      </el-select>
      <el-select v-model="selectedShell" class="w-32">
        <el-option label="/bin/sh" value="/bin/sh" />
        <el-option label="/bin/bash" value="/bin/bash" />
        <el-option label="/bin/ash" value="/bin/ash" />
      </el-select>
      <el-button
        type="primary"
        :disabled="!selectedContainer || loading"
        @click="connect"
      >
        {{ connected ? tt("重新连接") : tt("连接") }}
      </el-button>
      <el-button @click="disconnect">{{ $tt("断开") }}</el-button>
    </div>
    <div
      ref="terminalHost"
      class="h-[480px] overflow-hidden rounded bg-[#111827] p-2"
    />
  </el-dialog>
</template>
