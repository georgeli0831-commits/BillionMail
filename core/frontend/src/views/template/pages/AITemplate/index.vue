<template>
	<div class="wrapper">
		<TemplateLayout />
		<div class="page-tit">
			<span class="tit-content">{{ $t('template.ai.title') }}</span>
			<n-tag>仅草稿，发信未开通</n-tag>
			<router-link to="/template">返回模板</router-link>
		</div>

		<n-alert v-if="error" type="error" role="alert">{{ error }}</n-alert>
		<div class="ai-container">
			<div class="chat-area">
				<!-- <div class="model-select">
					<n-card>
						<div class="flex justify-start items-center gap-15px">
							<n-select v-model:value="currentModelTitle" class="flex-1" :options="modelList"
								label-field="title" value-field="title" @update:value="changeModel">
							</n-select>
						</div>
					</n-card>
				</div> -->

				<div ref="answerRef" class="answer" @wheel="handleScroll">
					<n-card class="answer-card" :bordered="false" :content-style="{ height: '100%' }">
						<n-scrollbar ref="chatScrollRef" trigger="none" class="h-full p-16px">
							<div v-if="chatRecord.size == 0" class="answer-container">
								<div class="ask-content">
									<div class="pic">
										<i
											class="i-material-symbols:account-circle text-6 text-[var(--color-primary-hover-1)]"></i>
									</div>
									<div class="text">
										{{ $t('template.ai.greeting') }}
									</div>
								</div>
							</div>
							<div ref="scrollWrapperRef">
								<template v-for="item in chatRecord" :key="item[0]">
									<div class="answer-container">
										<div class="ask-content">
											<div class="pic">
												<i
													class="i-material-symbols:account-circle text-6 text-[var(--color-primary-hover-1)]"></i>
											</div>
											<div class="text">
												{{ item[0].split('_+_')[0] }}
											</div>
										</div>
										<!-- <n-spin :description="$t('template.ai.loading.description')" :show="generateShow"> -->
										<div class="answer-content">
											<div class="pic">
												<span class="text-4 text-[var(--color-primary-hover-1)]">{{
													$t('template.ai.brandName')
												}}</span>
											</div>
											<div class="text">
												<MarkdownRender
													v-for="(_item, _index) in item[1]"
													:key="_index"
													:content="removeSignCode(_item)"
													:chat-record-key="item[0]"
													class="mb-4"
													@code-render="handleCodeRender">
												</MarkdownRender>
											</div>
											<div class="answer-tool">
												<div class="tool-item" @click="handleRegenerate(item[0].toString())">
													<i class="i-ri:refresh-line text-5"></i>
													<span>{{ $t('template.ai.buttons.regenerate') }}</span>
												</div>
												<n-popover trigger="hover">
													<template #trigger>
														<div class="tool-item">
															<i class="i-ri:information-2-fill text-5"></i>
															<span>{{ $t('template.ai.buttons.info') }}</span>
														</div>
													</template>
													<div
														v-if="usageRecord.get(item[0])"
														class="flex justify-start items-center gap-2.5">
														<div
															v-for="(info, info_key) in usageRecord.get(item[0])"
															:key="info_key">
															<span class="fw-bold">{{ info_key }}: </span>
															<span>{{ info }}</span>
														</div>
													</div>
												</n-popover>
											</div>
										</div>
										<!-- </n-spin> -->
									</div>
								</template>
							</div>
						</n-scrollbar>
					</n-card>
				</div>
				<n-card class="question-card" :bordered="false">
					<div class="question-card-content">
						<n-input
							v-model:value="questionContent"
							type="textarea"
							class="question-input"
							:autosize="{ minRows: 4 }"
							:placeholder="$t('template.ai.welcomeMessage', { domain: displayBrand })"
							:disabled="saving"
							@keydown.enter="generate">
						</n-input>
						<div class="question-tools">
							<div class="flex justify-start gap-10px">
								<div class="w-160px">
									<n-select
										:value="currentModelKey"
										:placeholder="
											modelOptions.length ? '请选择 AI 模型' : '暂无可用模型，请先到设置中配置'
										"
										:disabled="isChat"
										:options="modelOptions"
										:consistent-menu-width="false"
										label-field="label"
										value-field="value"
										@update:value="changeModel">
									</n-select>
								</div>
								<div class="flex justify-start items-center">
									<n-checkbox v-model:checked="useSpinTax" style="flex-shrink: 0">
										多种措辞
									</n-checkbox>
									<n-input-number
										v-if="useSpinTax"
										v-model:value="spinTaxLength"
										placeholder=""
										class="w-50px"
										:show-button="false"
										style="flex-shrink: 0"
										:disabled="!useSpinTax">
									</n-input-number>
								</div>
							</div>
							<span class="text-secondary"
								>AI 生成会消耗模型 token 额度。请勿填写客户隐私信息。保存不会发信。</span
							>
							<n-button
								v-if="!isChat"
								type="primary"
								:disabled="saving || !questionContent.trim()"
								@click="generate()"
								><i class="i-icon-park-twotone:arrow-circle-up mr-4px" aria-hidden="true"></i>AI
								写草稿</n-button
							>
							<n-button v-else @click="stopChat(store)"
								><i class="i-svg-spinners:pulse-2 mr-4px" aria-hidden="true"></i>停止生成</n-button
							>
						</div>
					</div>
				</n-card>
			</div>
			<div ref="editorArea" class="view-area">
				<n-card>
					<div class="editor-actions">
						<strong>{{ previewTit || '邮件正文' }}</strong>
						<n-button
							type="primary"
							:disabled="!previewCode.trim() || isChat || saving || opening"
							:loading="saving"
							@click="saveMailDraft"
							>保存邮件草稿</n-button
						>
					</div>
					<p v-if="opening">正在打开草稿…</p>
					<p v-else-if="isChat">AI 正在起草，生成完成后可直接修改。</p>
					<VisualMail v-else :value="previewCode" :disabled="saving" @update:value="manualEdit" />
					<p v-if="manual" role="status">有手动修改，请记得保存。</p>
				</n-card>
			</div>
		</div>
	</div>
</template>

<script setup lang="ts">
import { Message } from '@/utils'
import {
	initialTemplateInfo,
	sendChat,
	removeHtmlCodeBlockMarkers,
	getHtmlTemplateContent,
	saveCodeChange,
	stopChat,
	disposeChat,
	removeSignCode,
	getContentFromTitleTags,
} from './controller'
import MarkdownRender from './components/MarkdownRender.vue'
import { useTemplateStore } from './store'
import { TemplateStore } from './dto'

const TemplateLayout = defineAsyncComponent(() => import('../../components/TemplateLayout.vue'))
const VisualMail = defineAsyncComponent(() => import('../../components/VisualMail.vue'))
const store = useTemplateStore()
provide<TemplateStore>('modelStore', store)
const {
	chatId,
	modelList,
	currentModelTitle,
	previewCode,
	questionContent,
	chatRecord,
	currentChatRecordKey,
	currentModel,
	isChat,
	error,
	chatScrollRef,
	scrollWrapperRef,
	scrollable,
	chatInfo,
	previewTit,
	usageRecord,
	useSpinTax,
	spinTaxLength,
} = store
const route = useRoute()

const opening = ref(true)
const manual = ref(false)
const editorArea = ref<HTMLElement>()
function manualEdit(value: string) {
	manual.value = true
	previewCode.value = value
	previewTit.value = getContentFromTitleTags(value)
}
async function generate(event?: KeyboardEvent) {
	if (
		saving.value ||
		isChat.value ||
		opening.value ||
		!questionContent.value.trim() ||
		event?.isComposing ||
		event?.shiftKey
	)
		return
	event?.preventDefault()
	if (manual.value && !window.confirm('重新生成会替换尚未保存的修改，继续吗？')) return
	const previous = previewCode.value
	await sendChat(store, event)
	if (previous !== previewCode.value) manual.value = false
	if (previewCode.value && !error.value) editorArea.value?.scrollIntoView({ block: 'nearest' })
}
const saving = ref(false)
const modelKey = (item: { supplierName: string; modelId: string }) =>
	JSON.stringify([item.supplierName, item.modelId])
const currentModelKey = computed(() =>
	currentModel.value.supplierName && currentModel.value.modelId
		? modelKey(currentModel.value)
		: null
)
const displayBrand = computed(() =>
	!chatInfo.value.domain || chatInfo.value.domain === 'draft.local.invalid'
		? '您的品牌'
		: chatInfo.value.domain
)
const modelOptions = computed(() =>
	modelList.value.map(item => ({
		label: `${item.supplierName} · ${item.title || item.modelId}`,
		value: modelKey(item),
	}))
)

chatId.value = route.params.chatId as string

/**
 * @description Handle model select
 */
function changeModel(value: string) {
	const selected = modelList.value.find(item => modelKey(item) === value)
	if (selected) {
		currentModel.value = selected
		currentModelTitle.value = selected.title
	}
}

/**
 * @description Get html template code content
 */
getHtmlTemplateContent(store)
	.catch(() => {})
	.finally(() => {
		opening.value = false
	})

/**
 * @description Initial chatInfo and modelList
 */
initialTemplateInfo(store)

/**
 * @description Render page code
 */
function handleCodeRender(data: { code: string; key: string }) {
	if (isChat.value && data.key == currentChatRecordKey.value) {
		previewCode.value = removeSignCode(removeHtmlCodeBlockMarkers(data.code))
		previewTit.value = getContentFromTitleTags(previewCode.value)
	}
}

/**
 * @description Regenerate
 */
function handleRegenerate(key: string) {
	questionContent.value = key.split('_+_')[0]
	void generate()
}

/**
 * @description Listen scroll wrapper for height-change
 */
function scrollWrapperHeightChange(timer?: any, index = 0) {
	let timeoutTimer = timer || null
	let startIndex = index
	if (startIndex >= 6) {
		return
	}
	if (timeoutTimer) {
		clearTimeout(timer)
		timeoutTimer = null
	}
	if (scrollWrapperRef.value?.offsetHeight) {
		chatScrollRef.value.scrollTo({ left: 0, top: scrollWrapperRef.value.offsetHeight })
		startIndex++
		return
	} else {
		startIndex++
		timeoutTimer = setTimeout(() => {
			scrollWrapperHeightChange(timeoutTimer, startIndex)
		}, 100)
	}
}
/**
 * @description If user scroll then stop n-scrollbar behavior
 */
function handleScroll(event: WheelEvent) {
	if (event.deltaY < 0) {
		scrollable.value = false
	}
}

/** Save the existing email template/chat draft without opening a send task. */
async function saveMailDraft() {
	if (saving.value || isChat.value) return
	saving.value = true
	try {
		if (await saveCodeChange(store)) {
			manual.value = false
			Message.success('草稿已保存，未发送邮件。')
		}
	} finally {
		saving.value = false
	}
}

onUnmounted(() => disposeChat(store))

onMounted(() => {
	scrollWrapperHeightChange()
})
</script>

<style lang="scss" scoped>
@use '@/styles/index' as base;
@use '../../mixin.scss';

.wrapper {
	display: flex;
	flex-direction: column;
	width: 100%;
	height: 100%;
	padding: 20px 24px;
	overflow: hidden;

	.page-tit {
		display: flex;
		flex-direction: row;
		justify-content: start;
		align-items: center;
		margin-bottom: 16px;
		.tit-content {
			font-size: 18px;
			color: var(--color-text-1);
			font-weight: bold;
		}
	}

	.ai-container {
		flex: 1;
		display: flex;
		width: 100%;
		gap: 16px;
		overflow: hidden;

		.chat-area {
			display: flex;
			flex-direction: column;
			width: 36%;
			max-width: 520px;
			min-width: 390px;
			gap: 16px;

			.answer {
				flex: 1;
				flex-shrink: 1;
				overflow: hidden;

				.answer-card {
					--n-padding-top: 0;
					--n-padding-left: 0;
					--n-padding-right: 0;
					--n-padding-bottom: 0;
					height: 100%;
				}

				.answer-container {
					& + .answer-container {
						margin-top: 16px;
					}

					.ask-content {
						margin-bottom: 16px;
					}

					.answer-content {
						background: var(--color-bg-2);
					}

					.ask-content,
					.answer-content {
						display: flex;
						flex-direction: column;
						padding: 16px;
						border-radius: 4px;
						gap: 10px;
						background: var(--color-bg-3);

						.pic {
							display: flex;
							align-items: center;
						}

						.text {
							line-height: 24px;
							font-size: 14px;
							:deep(a) {
								text-decoration: underline;
							}
						}

						@mixin item-tool {
							display: inline-flex;
							gap: 5px;
							padding: 5px 10px;
							align-items: center;
							font-size: 12px;
							border-radius: 3px;
							transition: 0.1s all ease-in-out;
							cursor: pointer;

							&:hover {
								background: var(--color-primary-1);
								color: #fff;
							}

							&:active {
								background: var(--color-primary-3);
							}
						}

						.answer-tool {
							display: flex;
							justify-content: flex-end;
							gap: 10px;
							padding-top: 16px;
							border-top: 1px solid var(--color-border-1);

							.tool-item {
								@include item-tool();
							}
						}
					}
				}
			}

			.question-card {
				.question-card-content {
					position: relative;
				}

				.question-input {
					--n-padding-left: 12px;
					--n-padding-right: 12px;
					--n-padding-vertical: 12px;
					--n-font-size: 14px;
					min-height: 100px;
					max-height: 240px;
					padding-bottom: 8px;
				}

				.question-tools {
					display: flex;
					flex-wrap: wrap;
					gap: 10px;
					align-items: center;
					justify-content: space-between;
					width: 100%;
					padding: 8px 0 0;

					.send-btn {
						@include base.row-flex-start;
						gap: 10px;

						i {
							cursor: pointer;
						}
					}
				}
			}
		}

		.view-area {
			flex: 1;
			min-width: 0;
			overflow: auto;
		}

		.n-card {
			--n-padding-top: 16px;
			--n-padding-left: 16px;
			--n-padding-right: 16px;
			--n-padding-bottom: 16px;
		}
	}
}
.editor-actions,
.page-tit {
	display: flex;
	align-items: center;
	flex-wrap: wrap;
	gap: 10px;
	justify-content: space-between;
	margin-bottom: 12px;
	overflow-wrap: anywhere;
}
@media (max-width: 1040px) {
	.wrapper {
		height: auto;
		overflow: visible;
		padding: 12px;
	}
	.wrapper .ai-container {
		width: 100%;
		overflow: visible;
		flex-direction: column;
	}
	.wrapper .ai-container .chat-area {
		width: 100%;
		min-width: 0;
		max-width: 100%;
	}
	.wrapper .ai-container .chat-area .answer {
		flex: auto;
		height: clamp(100px, 20dvh, 200px);
	}
	.wrapper .ai-container .chat-area .question-card .question-tools > div {
		flex-wrap: wrap;
	}
	.wrapper .ai-container .view-area {
		overflow: visible;
	}
	.wrapper :deep(.n-card__content) {
		padding: 12px;
	}
}
</style>
