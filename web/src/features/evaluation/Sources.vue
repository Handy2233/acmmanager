<script setup lang="ts">
import { timestamp } from '../../shared/format'
import { sourceChannel, sourceStatus, type Meta } from './types'

defineProps<{ meta: Meta }>()
</script>
<template>
  <section class="card">
    <div class="card-head">
      <h2>数据覆盖</h2>
      <span class="mini">截至 {{ timestamp(meta.asOf) }} · 规则 {{ meta.ruleVersion }}</span>
    </div>
    <div class="table-scroll" v-if="meta.sources.length">
      <table class="responsive">
        <thead><tr><th>来源</th><th>采集方式</th><th>覆盖情况</th><th>说明</th></tr></thead>
        <tbody>
          <tr v-for="(s,i) in meta.sources" :key="i">
            <td><strong>{{ s.platform }}</strong></td>
            <td data-title="采集方式">{{ sourceChannel[s.channel] }}</td>
            <td data-title="覆盖情况"><span class="tag" :class="s.status === 'complete' ? 'ok' : 'warn'">{{ sourceStatus[s.status] }}</span></td>
            <td><div><p>{{ s.note }}</p><p class="mini" v-if="s.coveredFrom || s.coveredUntil">{{ timestamp(s.coveredFrom) }} 至 {{ timestamp(s.coveredUntil) }}</p></div></td>
          </tr>
        </tbody>
      </table>
    </div>
    <p v-else class="hint pad-bottom">暂无可核验的数据来源。缺失记录不能推断为没有训练。</p>
  </section>
</template>
