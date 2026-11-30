<template>
	<div class="wrapper">
		<div class="page-tit">
			<span class="tit-content">{{ $t('template.ai.title') }}</span>
			<n-tag type="warning">仅草稿，发信未开通</n-tag>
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
							@keydown.enter="e => sendChat(store, e)">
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
										Spintax
									</n-checkbox>
									<n-input-number
										v-model:value="spinTaxLength"
										placeholder=""
										class="w-50px"
										:show-button="false"
										style="flex-shrink: 0"
										:disabled="!useSpinTax">
									</n-input-number>
								</div>
							</div>
							<span class="text-secondary">生成会消耗模型 token 额度；仅保存邮件草稿。</span>
							<div class="send-btn">
								<!-- <i
                                class="i-icon-park-twotone:new-picture text-8 text-[var(--color-primary-1)] hover-text-[var(--color-primary-hover-1)]"></i> -->
								<i
									v-if="!isChat"
									class="i-icon-park-twotone:arrow-circle-up text-8 text-[var(--color-primary-1)] hover-text-[var(--color-primary-hover-1)]"
									@click="sendChat(store)"></i>
								<i
									v-else
									class="i-svg-spinners:pulse-2 text-8 text-[var(--color-primary-1)] hover-text-[var(--color-primary-hover-1)]"
									@click="stopChat(store)"></i>
							</div>
						</div>
					</div>
				</n-card>
			</div>
			<div class="view-area">
				<n-card style="height: 100%">
					<div style="height: calc(100vh - 165px)">
						<div class="h-10 flex justify-between items-center gap-2.5 mb-5">
							<div class="flex justify-start items-center gap-2.5">
								<n-button-group size="small">
									<n-button
										:type="previewStatus == 'view' ? 'primary' : 'default'"
										@click="previewStatus = 'view'">
										<template #icon>
											<i class="i-mingcute:eye-2-fill text-5"></i>
										</template>
										{{ $t('template.ai.buttons.view') }}
									</n-button>
									<n-button
										:type="previewStatus == 'edit' ? 'primary' : 'default'"
										@click="previewStatus = 'edit'">
										<template #icon>
											<i class="i-tdesign:code text-5"></i>
										</template>
										{{ $t('template.ai.buttons.edit') }}
									</n-button>
								</n-button-group>
								<span v-if="previewStatus == 'edit'">{{
									$t('template.ai.tips.saveShortcut')
								}}</span>
							</div>
							<span class="text-4 fw-bold">{{ previewTit }}</span>
							<n-button
								style="width: 134px"
								type="primary"
								:disabled="!previewCode || isChat || saving"
								:loading="saving"
								@click="saveMailDraft">
								<template #icon>
									<i class="i-mingcute:save-2-line"></i>
								</template>
								保存邮件草稿
							</n-button>
						</div>
						<n-scrollbar style="height: calc(100% - 40px)">
							<iframe
								v-if="previewStatus == 'view'"
								sandbox=""
								referrerpolicy="no-referrer"
								:srcdoc="previewCode"
								frameborder="0"
								class="w-100%"
								style="height: calc(100vh - 224px)"></iframe>
							<BtEditor
								v-else
								v-model:value="previewCode"
								style="height: calc(100vh - 217px)"
								@save="saveCodeChange(store)">
							</BtEditor>
						</n-scrollbar>
					</div>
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
import BtEditor from '@/components/base/bt-editor/index.vue'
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

const previewStatus = ref('view')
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
getHtmlTemplateContent(store).catch(() => {})

/**
 * @description Initial chatInfo and modelList
 */
initialTemplateInfo(store)

/**
 * @description Render page code
 */
function handleCodeRender(data: { code: string; key: string }) {
	if (data.key == currentChatRecordKey.value) {
		previewCode.value = removeSignCode(removeHtmlCodeBlockMarkers(data.code))
		previewTit.value = getContentFromTitleTags(previewCode.value)
	}
}

/**
 * @description Regenerate
 */
function handleRegenerate(key: string) {
	questionContent.value = key.split('_+_')[0]
	sendChat(store)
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
	if (scrollWrapperRef.value.offsetHeight) {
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
		if (await saveCodeChange(store)) Message.success('邮件草稿已保存；发信未开通。')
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
			min-width: 420px;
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
					min-height: 160px;
					max-height: 240px;
					padding-bottom: 46px;
				}

				.question-tools {
					position: absolute;
					left: 0;
					bottom: 0;
					display: flex;
					align-items: center;
					justify-content: space-between;
					width: 100%;
					padding: 0 12px 12px;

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
			overflow: hidden;
		}

		.n-card {
			--n-padding-top: 16px;
			--n-padding-left: 16px;
			--n-padding-right: 16px;
			--n-padding-bottom: 16px;
		}
	}
}
</style>
