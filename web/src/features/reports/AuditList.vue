<script setup lang="ts">
import { get } from '../../api/client'
import Feedback from '../../components/Feedback.vue'
import { timestamp } from '../../shared/format'
import { useResource } from '../../shared/state'
import type { AuditRecord } from './types'

const {data,loading,error,reload}=useResource(signal=>get<AuditRecord[]>('/audit',signal))
const labels: Record<string,string> = {
  'device.pairing':'生成设备配对码','device.revoke':'撤销设备配对',
  'practice.import':'导入训练提交',sync_practice:'同步练习汇总',
  request_sync:'发起同步',sync_account:'同步提交','feed.refresh':'刷新赛程','contest.create':'创建训练赛','contest.update':'更新赛况',
  'contest.attendance':'核对出勤','contest.roster':'调整应到名单','contest.scoring':'调整比赛计分',
  'collector.enable':'开启采集授权','collector.revoke':'撤销采集授权','collector.install':'配置采集授权',
  'import.confirm':'确认导入','selection.lock':'锁定选拔',
  'task.assign':'布置任务','task.claim':'提交完成说明','task.decision':'核验任务',
  'log.record':'保存小结','log.review':'核验小结','report.publish':'发布报告','report.batch':'批量发布周报',
  'appeal.create':'申请更正','appeal.resolve':'处理更正',
}
</script>
<template>
  <section class="card">
    <div class="card-head"><h2>操作记录</h2><span class="mini">最近 100 条训练操作</span></div>
    <Feedback v-if="loading || error" :loading="loading" :error="error" @retry="reload" />
    <Feedback v-else-if="!data?.length" empty="尚无操作记录。" />
    <div class="table-scroll" v-else>
      <table class="responsive">
        <thead><tr><th>时间</th><th>操作人</th><th>操作</th><th>对象</th></tr></thead>
        <tbody>
          <tr v-for="item in data" :key="item.id">
            <td>{{ timestamp(item.recordedAt) }}</td>
            <td data-title="操作人">{{ item.actor }}</td>
            <td data-title="操作">{{ labels[item.action] ?? item.action }}</td>
            <td data-title="对象">{{ item.objectKey }}</td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
