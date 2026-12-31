<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft, ArrowUpRight, CheckCircle2 } from '@lucide/vue'
import { isCoach } from '../../api/client'
import PlatformBadge from '../../components/PlatformBadge.vue'
import ExtensionDownload from './ExtensionDownload.vue'
import GuideAddress from './GuideAddress.vue'
import { defaultServer, luoguExtension } from './extension'

const route = useRoute()
const back = computed(() => ({ path: '/settings/accounts', query: route.query }))
const browsers = {
  Chrome: {
    address: 'chrome://extensions/',
    mode: '开发者模式',
    load: '加载已解压的扩展程序',
    help: 'https://developer.chrome.com/docs/extensions/get-started/tutorial/hello-world?hl=zh-cn',
  },
  Edge: {
    address: 'edge://extensions/',
    mode: '开发人员模式',
    load: '加载解压缩的扩展',
    help: 'https://learn.microsoft.com/zh-cn/microsoft-edge/extensions/getting-started/extension-sideloading',
  },
}
const choice = ref<keyof typeof browsers>(/Edg\//.test(navigator.userAgent) ? 'Edge' : 'Chrome')
const browser = computed(() => browsers[choice.value])
</script>

<template>
  <div class="guide">
    <div class="page-head">
      <RouterLink class="text-button" :to="back"><ArrowLeft />返回平台账号</RouterLink>
      <ExtensionDownload>重新下载插件</ExtensionDownload>
    </div>
    <article class="card">
      <div class="card-head">
        <div class="row">
          <PlatformBadge platform="luogu" />
          <h1>洛谷插件侧载教程</h1>
        </div>
        <div class="tabs" aria-label="选择电脑浏览器">
          <button v-for="(_, name) in browsers" :key="name" :aria-pressed="choice === name"
            @click="choice = name">{{ name }}</button>
        </div>
      </div>
      <ol>
        <li>
          <h2>解压安装包</h2>
          <p>在电脑的下载列表里找到 <code>{{ luoguExtension.filename }}</code>，解压到固定目录。打开文件夹，确认能直接看到 <code>manifest.json</code>。安装后请保留这个目录。</p>
        </li>
        <li>
          <h2>在 {{ choice }} 加载插件</h2>
          <p>新建标签页，把下面的地址粘贴到浏览器地址栏并回车。</p>
          <GuideAddress label="扩展管理页地址" :address="browser.address" />
          <p>开启「{{ browser.mode }}」，点击「{{ browser.load }}」，选中上一步解压出的文件夹。若按钮名称略有不同，可查看
            <a :href="browser.help" target="_blank" rel="noopener noreferrer">{{ choice }} 官方说明<ArrowUpRight /></a>。
          </p>
        </li>
        <li>
          <h2>核对校队服务器</h2>
          <template v-if="defaultServer">
            <p>从浏览器扩展菜单打开「ACM Manager · 洛谷训练记录」。首次安装会自动使用下载时的工作台地址，核对无误后可直接配对。</p>
            <GuideAddress label="默认校队服务器地址" :address="defaultServer.origin" />
          </template>
          <p v-else class="amber">当前地址不受插件支持。请在插件的「服务器设置」中填写校队提供的 HTTPS 地址或可信局域网的私有 IPv4 地址。</p>
          <p>升级会沿用已保存的地址。需要切换时，进入「服务器设置」，点击「填入默认地址」或输入新地址，再点击「保存并切换」并允许访问。可用「测试当前连接」检查服务。</p>
          <p v-if="defaultServer?.origin.startsWith('http:')" class="mini">当前为 HTTP 连接，仅在可信的本机或私有局域网使用。公网服务器请使用 HTTPS。</p>
        </li>
        <li>
          <h2>配对本人的洛谷账号</h2>
          <p v-if="isCoach">请先核验队员的洛谷 UID。以下步骤由队员登录自己的校队账号后完成。</p>
          <p>在<RouterLink :to="back">平台账号</RouterLink>中绑定洛谷 UID。教练核验后，点击该行的「记录插件」，阅读说明并生成一次性配对码。配对码 10 分钟内有效，重新生成会停用旧设备。</p>
          <p>打开插件，确认服务器地址，粘贴配对码并勾选同意，点击「配对并启用」。请勿分享配对码。</p>
        </li>
      </ol>
      <div class="verify">
        <h2><CheckCircle2 />检查是否安装成功</h2>
        <p>重新打开洛谷题目页，正常提交一次并保留评测详情页直到终判。在校队工作台打开「记录插件」并刷新，检查最新上报。</p>
      </div>
    </article>
    <p class="hint">插件仅观察本人新提交的评测结果，不补抓历史，也不上传源码、密码或 Cookie。使用前请阅读<a href="https://www.luogu.com.cn/discuss/1368593" target="_blank" rel="noopener noreferrer">洛谷站务公告</a>，确认已获允许后再启用。</p>
  </div>
</template>

<style scoped>
.guide { max-width: 850px; margin: auto }
.guide .card-head { border-bottom: 1px solid var(--faint) }
h1 { font-size: 21px }
h2 { font-size: 16px }
ol { margin: 0; padding: 2px var(--gutter); list-style: none; counter-reset: step }
li { display: grid; grid-template-columns: minmax(0,1fr); gap: 9px; padding: 20px 0 20px 42px; position: relative; counter-increment: step }
li + li { border-top: 1px solid var(--faint) }
li::before { position: absolute; top: 19px; left: 0; content: counter(step); display: grid; place-items: center; width: 28px; height: 28px; border-radius: 50%; background: var(--mint); color: var(--green); font-weight: 650 }
p { color: var(--secondary); line-height: 1.75 }
code { background: var(--soft); color: var(--text); padding: 2px 5px; border-radius: 5px; font-size: 13px; overflow-wrap: anywhere }
p a { color: var(--green); text-decoration: underline; text-underline-offset: 3px; margin-inline: 3px }
p a .lucide { width: 14px; height: 14px; vertical-align: middle }
.verify { padding: 16px; margin: 0 var(--gutter) var(--gutter); border-radius: 10px; background: var(--hover) }
.verify h2 { display: flex; align-items: center; gap: 8px; color: var(--green); margin-bottom: 5px }
.hint { margin-top: 14px; color: var(--muted) }
@media (max-width: 520px) {
  h1 { font-size: 18px }
  li { padding-left: 0 }
  li h2 { margin-left: 38px }
}
</style>
