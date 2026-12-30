<template>
	<n-card size="small" title="Amanda · 选择收件人与写邮件" class="amanda">
		<n-flex align="center" justify="space-between" class="mb-12px">
			<span
				>{{ direct ? 'DirectMail · 订阅邮件' : 'Amanda · 阿里邮箱直发' }}，每人单独收到一封</span
			>
			<AmandaEngagement
				v-if="status?.can_set_limit"
				ref="engagement"
				:disabled="disabled || working" />
			<AmandaSchedules
				v-if="status?.can_set_limit"
				ref="schedules"
				:disabled="disabled || working" />
			<n-button
				size="small"
				:disabled="disabled || working"
				:loading="stage === 'loading'"
				@click="refresh">
				刷新额度和回执
			</n-button>
		</n-flex>
		<p class="text-secondary mb-12px">
			仅负责人本人可审核并确认发送。<span v-if="!direct">阿里邮箱禁止大量发送营销类开发信。</span>
		</p>
		<ComposeDraft
			v-show="!activeId || !status?.can_set_limit"
			ref="commonEditor"
			channel="amanda"
			:subject="shared.subject"
			:body="shared.body"
			:design="shared.design"
			:frozen="!!prepared || stage === 'sending'"
			@restore="restoreShared" />
		<div v-if="!reviewId && !otherCampaign && (reopened || status?.can_set_limit)" class="mb-12px">
			<n-button v-if="!reopened" size="small" :disabled="locked" @click="listDrafts">
				查看最近的名单草稿
			</n-button>
			<n-button v-else size="small" :disabled="disabled || working" @click="openDraft()">
				退出续办
			</n-button>
			<p v-if="recent?.length === 0" role="status">没有已保存的名单草稿。</p>
			<n-flex v-if="recent?.length" class="mt-8px">
				<n-button
					v-for="item in recent"
					:key="item.review_ids.join(',')"
					size="small"
					:disabled="locked"
					@click="openDraft(item)">
					名单 #{{ item.review_ids[0] }} · {{ item.review_ids.length }} 组 ·
					{{ new Date(item.updated_at * 1000).toLocaleString() }}
				</n-button>
			</n-flex>
		</div>
		<div v-if="activeId && draftNote" role="status" class="mb-12px">
			<p :class="{ 'text-error': draftProblem }">{{ draftNote }}</p>
			<n-button
				v-if="draftProblem && !needsRefresh"
				size="small"
				:disabled="working || disabled"
				@click="reset">
				放弃本页未保存的修改并重新读取
			</n-button>
			<p v-if="restored && !prepared">
				已恢复名单 #{{ activeId }} · {{ capacity / 50 }} 组。请核对收件人，打开草稿不会发送邮件。
			</p>
		</div>
		<template v-if="identity">
			<fieldset
				v-if="status?.directmail_from && !prepared && !otherCampaign && activeId"
				class="timing"
				:disabled="locked || resumeOnly">
				<legend>发信方式</legend>
				<div class="modes">
					<label><input v-model="direct" type="radio" :value="false" />Amanda 商务邮件</label>
					<label><input v-model="direct" type="radio" :value="true" />DirectMail 订阅邮件</label>
				</div>
				<p v-if="direct">
					仅向已登记订阅的客户发送，回复回到 Amanda。与 Amanda
					共用后台每日上限，阿里云另外计费和限额。
				</p>
				<p v-if="direct && !status.directmail_ready" role="status">
					DirectMail 尚未配置完成。可以写信和预览，暂不能发送。
				</p>
			</fieldset>
			<dl>
				<dt>发件人</dt>
				<dd>
					{{ identity.display_name }} &lt;{{
						direct ? identity.directmail_from : identity.sender
					}}&gt;
				</dd>
				<dt>{{ prepared?.send_at ? '定时可选' : '今日额度' }}</dt>
				<dd v-if="needsRefresh">发送后需刷新额度和回执</dd>
				<dd v-else>
					{{ prepared?.send_at ? '最多' : '剩余' }} {{ identity.remaining }} 封 / 每天
					{{ identity.daily_limit }} 封
				</dd>
			</dl>
			<details class="sender-details" :open="!!prepared">
				<summary>查看回信地址和公司落款</summary>
				<dl>
					<dt>回信地址</dt>
					<dd>{{ identity.reply_to }}</dd>
					<dt>发件主体</dt>
					<dd>{{ identity.company || '待确认' }}</dd>
					<dt>邮寄地址</dt>
					<dd>{{ identity.postal_address || '待确认' }}</dd>
				</dl>
			</details>
			<template v-if="canSetLimit && !prepared">
				<n-flex align="center" class="mt-12px">
					<span>{{
						status?.custom_limit ? '手动上限 · 每天 ' + status.custom_limit + ' 封' : '使用分周上限'
					}}</span>
					<n-button v-if="!editingLimit" size="small" :disabled="locked" @click="openLimit"
						>设置每日上限</n-button
					>
				</n-flex>
				<n-card v-if="editingLimit" size="small" class="mt-12px" title="Amanda 每日上限">
					<p v-if="!direct">
						阿里邮箱免费版全企业共享每天 2,000
						个外部收件人额度。单个账号另有动态限频，实际可发量可能更低。
					</p>
					<p class="my-12px">
						手动上限为 1 到 2,000 封，持续生效。输入 0 恢复分周上限（每天 5、10、15、25、40
						封）。每批最多 {{ maxBatchSize }} 人，发送数量由你选定。
					</p>
					<n-flex align="center">
						<n-input
							v-model:value="limitText"
							:disabled="stage !== 'limit' || disabled"
							:input-props="{ inputmode: 'numeric' }"
							style="width: min(180px, 100%)"
							aria-label="Amanda 每日上限">
							<template #suffix>封 / 天</template>
						</n-input>
						<n-button :disabled="stage !== 'limit' || disabled" @click="limitText = '0'"
							>恢复分周上限</n-button
						>
					</n-flex>
					<p v-if="targetLimit === null" class="mt-12px" role="alert">
						请输入 0 到 2,000 之间的整数。
					</p>
					<n-checkbox
						v-else
						v-model:checked="limitConfirmed"
						class="mt-12px"
						:disabled="!limitChanged">
						我确认{{
							targetLimit === 0
								? '恢复分周上限'
								: '将 Amanda 的每日上限设为 ' + targetLimit + ' 封'
						}}。
					</n-checkbox>
					<p class="text-secondary my-12px">
						保存只会更新额度，不会解锁外发或发送邮件。保存后请重新勾选收件人。
					</p>
					<n-flex>
						<n-button :disabled="stage !== 'limit'" @click="cancelLimit">取消</n-button>
						<n-button
							type="primary"
							:loading="stage === 'saving'"
							:disabled="!limitChanged || !limitConfirmed"
							@click="saveLimit"
							>保存每日上限</n-button
						>
					</n-flex>
				</n-card>
			</template>
			<AmandaPace
				v-if="status && (status.interval_seconds || status.bounce_24h) && !prepared"
				:status="status"
				:direct="direct"
				:disabled="locked"
				:saving="stage === 'pace'"
				@change="changePace" />
			<n-alert
				v-if="reason && !needsRefresh && !prepared && !status?.batch_paused"
				type="warning"
				class="mt-12px"
				role="status"
				>{{ reason }}</n-alert
			>
		</template>
		<div
			v-if="message && timing.scheduled"
			ref="scheduleNotice"
			class="review-start"
			tabindex="-1"></div>
		<n-alert
			v-if="message"
			:type="
				message === savedNotice ||
				message === intervalNotice ||
				message === resumedNotice ||
				message.startsWith('定时任务 #')
					? 'success'
					: needsRefresh
						? 'info'
						: 'warning'
			"
			class="mt-12px"
			role="status"
			>{{ message }}</n-alert
		>
		<section
			v-if="checkpoint && !prepared && activeId && !otherCampaign && status?.can_set_limit"
			class="resume-panel"
			aria-label="继续未提交的邮件">
			<strong
				>本名单已尝试 {{ checkpoint.attempted }} 人 · 未提交
				{{ checkpoint.remaining.length }} 人</strong
			>
			<p>已受理、退信、未受理和结果待核实的地址都不补发。</p>
			<template v-if="checkpoint.remaining.length && !resumeOnly">
				<p v-if="checkpoint.tracked && design && status.tracking_available">
					点击续发将沿用打开和点击记录。可在审核前关闭。
				</p>
				<p v-else-if="checkpoint.tracked">
					当前无法恢复打开和点击记录，请先核对图文模板和追踪设置。
				</p>
				<p>沿用 {{ checkpoint.direct ? 'DirectMail' : 'Amanda' }}，核对并确认后才会发送。</p>
				<n-button
					type="primary"
					:disabled="disabled || working || (draftProblem && !needsRefresh)"
					@click="selectUnsubmitted">
					仅续发未提交的 {{ checkpoint.remaining.length }} 人
				</n-button>
			</template>
			<template v-else-if="resumeOnly">
				<p>续发模式已开启，只能从未提交的名单中勾选。请核对收件人和邮件内容。</p>
				<p v-if="checkpoint.tracked && !tracking">本次未开启打开和点击记录，请核对下方选项。</p>
				<n-button :disabled="locked" @click="leaveResume">退出续发模式</n-button>
			</template>
		</section>
		<slot
			name="recipients"
			:reopened="!!reopened"
			:prepared="!!prepared"
			:active="!!activeId"
			:preview-locked="locked || otherCampaign" />
		<div ref="composeStart" class="compose-start" tabindex="-1" aria-label="开始写邮件"></div>
		<AmandaWriter
			v-if="!otherCampaign && !prepared && status?.can_set_limit"
			:disabled="locked || experimentActive"
			:replace="!!(body || subject || overridesCount)"
			@apply="applyAI" />
		<AmandaTextEditor
			v-if="!activeId && !otherCampaign && status?.can_set_limit"
			ref="textEditor"
			v-model:subject="subject"
			v-model:body="body"
			v-model:design="design"
			:saving="savingDraft"
			:bound="!!activeId"
			:save-note="saveNote"
			:selected="0"
			:overrides="0"
			:bytes="bodyBytes"
			:disabled="locked"
			@save="saveDraft" />
		<div v-else-if="!activeId && !otherCampaign && (body || subject)" class="draft-sample">
			<strong>{{ subject }}</strong>
			<pre>{{ body }}</pre>
		</div>
		<p v-if="otherCampaign" class="mt-12px">此名单已提交营销任务，不能改用 Amanda 发送。</p>
		<p v-else-if="!activeId" class="text-secondary mt-12px">
			点邮箱旁的「预览」查看草稿。核对并保存名单后，可选「立即发送」或「定时发送」，也能逐封修改。
		</p>
		<template v-else-if="identity">
			<template v-if="!prepared">
				<fieldset v-if="status?.can_set_limit && !otherCampaign" class="timing" :disabled="locked">
					<legend>发送时间</legend>
					<div class="modes">
						<label><input v-model="timing.scheduled" type="radio" :value="false" />立即发送</label>
						<label><input v-model="timing.scheduled" type="radio" :value="true" />定时发送</label>
					</div>
					<template v-if="timing.scheduled">
						<div class="schedule-options">
							<label
								>按哪个时区选择
								<select v-model="timing.zone" aria-label="发送时区">
									<option v-for="[id, label] in zones" :key="id" :value="id">{{ label }}</option>
								</select>
							</label>
							<label
								>发送日期<input v-model="timing.day" type="date" aria-label="发送日期"
							/></label>
							<label
								>发送时刻<input v-model="timing.time" type="time" aria-label="发送时刻"
							/></label>
							<label
								>截止时刻（可选）<input v-model="stopTime" type="time" aria-label="截止时刻"
							/></label>
						</div>
						<div role="status">
							<p v-if="scheduleWarning">{{ scheduleWarning }}</p>
							<p v-else-if="stopSlot.at">
								截止于 {{ inZone(stopSlot.at, timing.zone) }}。到点不再开始下一封，剩余邮件不补发。
							</p>
							<div v-else-if="slotTime.at" class="time-lines">
								<strong v-for="line in times(slotTime.at, timing.zone)" :key="line">{{
									line
								}}</strong>
							</div>
						</div>
						<small
							>不填截止时刻就不设截止时间，早于发送时刻按次日计算。到点后按名单逐封发送。请提前至少
							1 分钟确认，可选未来 30 天。额度每天北京时间 08:00 更新，定时不预占额度。超过预定时间
							15 分钟仍未开始，该批将停止。</small
						>
					</template>
				</fieldset>
				<p class="mt-16px">
					<strong>本次已选 {{ selected.length }} 人</strong>
					<span v-if="!needsRefresh">
						· 可选 {{ available.length }} 人 · {{ futureDay ? '当日上限' : '今日剩余' }}
						{{ allowance }} 封
					</span>
				</p>
				<p v-if="repeatCount" role="status" class="repeat-note">
					已选中 {{ repeatCount }} 位发过邮件的客户。上次发送时间按北京时间显示。
				</p>
				<p v-if="refreshedAttempts && !resumeOnly" class="text-secondary mt-8px" role="status">
					已保留未提交的勾选。刚发过的邮箱需要再次勾选，结果待核实的邮箱暂不可选。
				</p>
				<n-flex class="mt-12px" align="center">
					<n-input
						v-model:value="countText"
						:disabled="locked || !available.length"
						:input-props="{ inputmode: 'numeric' }"
						style="width: min(160px, 100%)"
						placeholder="本次数量"
						clearable
						aria-label="本次发送数量"
						@keydown.enter.prevent="selectCount">
						<template #suffix>人</template>
					</n-input>
					<n-button size="small" :disabled="locked || targetCount === null" @click="selectCount">
						按顺序选取
					</n-button>
					<n-button
						size="small"
						:disabled="locked || !withinLimit.length"
						@click="selectFirst(withinLimit.length)">
						{{ withinLimit.length === available.length ? '全选' : '选取额度内前' }}
						{{ withinLimit.length }} 人
					</n-button>
					<n-button
						size="small"
						text
						:disabled="locked || (!selected.length && !countText)"
						@click="selectFirst(0)"
						>清空</n-button
					>
				</n-flex>
				<p v-if="countText" class="mt-8px" role="status">
					{{ countHint }}
				</p>
				<p v-if="historyNotice" role="status" class="mt-8px">{{ historyNotice }}</p>
				<section v-if="retryOptions.length" class="retry-options" aria-label="按上次退信选择">
					<p>按上次发信结果替换勾选，保留原名单。</p>
					<n-flex>
						<n-button
							v-for="option in retryOptions"
							:key="option.reason"
							:disabled="locked || !!countText"
							@click="selectReason(option.reason)">
							只选{{ option.label }} {{ option.addresses.length }} 人
						</n-button>
					</n-flex>
					<p>
						只处理客户要求的邮件。先确认限频解除或向阿里核实反垃圾误判，再由负责人解除暂停，用
						Amanda 重新定时审核。
					</p>
				</section>
				<n-checkbox-group
					v-model:value="selected"
					:disabled="locked || !!countText"
					class="addresses my-12px"
					aria-label="本次批量发送收件人">
					<n-checkbox
						v-for="email in eligible"
						:key="email"
						:value="email"
						:disabled="blocked.has(email) || locked || !!countText">
						{{ email }}
						<span v-if="contactLabel(email)"> · {{ contactLabel(email) }}</span>
						<span v-if="blocked.has(email)"> · {{ blocked.get(email) }}</span>
						<span v-else-if="prior.has(email)" class="sent-mark">{{ prior.get(email) }}</span>
					</n-checkbox>
				</n-checkbox-group>
				<select
					v-if="eligible.length"
					class="choose-copy mb-12px"
					aria-label="预览名单中的邮件"
					:disabled="locked"
					@change="previewFromList">
					<option value="">选一位客户预览草稿</option>
					<option v-for="email in eligible" :key="email" :value="email">
						{{ email }}
					</option>
				</select>
				<AmandaTextEditor
					ref="textEditor"
					v-model:subject="subject"
					v-model:body="body"
					v-model:design="design"
					:saving="savingDraft"
					:bound="!!activeId"
					:save-note="saveNote"
					:selected="selected.length"
					:overrides="overridesCount"
					:bytes="bodyBytes"
					:disabled="locked || experimentActive"
					@save="saveDraft" />
				<div v-if="!experimentActive" class="merge-summary">
					<n-button
						v-if="!overridesCount && !hasFields(subject + body)"
						size="small"
						:disabled="locked || !selected.length"
						@click="fieldMode = !fieldMode">
						{{ personal ? '使用统一正文' : '逐人编辑' }}
					</n-button>
					<p v-if="coverage" role="status">{{ coverage }}</p>
					<p v-if="overridesCount">已有 {{ overridesCount }} 封单独修改，不会跟随共用文案改变。</p>
				</div>
				<section v-if="current && !experimentActive" class="personal-copy">
					<n-flex align="center">
						<strong>逐封核对 · {{ cursor + 1 }} / {{ copies.length }}</strong>
						<n-button size="small" :disabled="locked || !cursor" @click="cursor--">上一封</n-button>
						<n-button
							size="small"
							:disabled="locked || cursor + 1 >= copies.length"
							@click="cursor++"
							>下一封</n-button
						>
						<n-button
							v-if="overrides[current.recipient]"
							size="small"
							:disabled="locked"
							@click="undoCopy"
							>恢复共用文案</n-button
						>
					</n-flex>
					<select
						v-model.number="cursor"
						class="choose-copy"
						:disabled="locked"
						aria-label="选择要编辑的收件人">
						<option v-for="(item, i) in copies" :key="item.recipient" :value="i">
							{{ i + 1 }} · {{ item.recipient }}{{ overrides[item.recipient] ? ' · 独立文案' : '' }}
						</option>
					</select>
					<p class="contact-detail">
						<bdi>{{ current.recipient }}</bdi
						><template v-if="currentDetail"><br />{{ currentDetail }}</template>
					</p>
					<AmandaWriter
						:key="current.recipient"
						individual
						:replace="true"
						:disabled="locked || !!otherCampaign || !subject.trim() || !body.trim()"
						@apply="applyIndividual" />
					<n-input
						:value="current.subject"
						aria-label="此人邮件主题"
						:disabled="locked"
						:maxlength="160"
						@update:value="revise('subject', $event)" />
					<n-input
						:value="current.body"
						type="textarea"
						aria-label="此人邮件正文"
						:disabled="locked"
						:autosize="{ minRows: 4, maxRows: 12 }"
						:maxlength="32000"
						@update:value="revise('body', $event)" />
					<small>这里的修改仅属于当前名单和收件人。换设备后请打开同一份名单草稿，重新审核。</small>
					<n-flex align="center"
						><n-button
							size="small"
							:loading="savingDraft"
							:disabled="locked || !!textEditor?.chosen"
							@click="saveDraft"
							>保存本批修改</n-button
						>
						<small v-if="savedMessage" role="status">本批修改已保存。</small></n-flex
					>
				</section>
				<p v-if="copyError" role="alert" class="merge-error">{{ copyError }}</p>
				<p v-if="!selected.length" class="merge-error">先勾选要发给谁，再审核邮件。</p>
				<div
					v-if="design && status?.tracking_available && status?.can_set_limit"
					class="tracking-option">
					<n-checkbox v-model:checked="tracking" :disabled="locked">记录打开和点击</n-checkbox>
					<small>
						仅本批图文邮件，发送后记录 30 天。只统计指向 OK Whip 官网或 WhatsApp
						的模板按钮和视频链接。
						图片代理、自动预取可能触发记录，无法确认本人阅读。请先确认收件人同意。
					</small>
				</div>
			</template>
			<AmandaExperiment
				v-if="status?.can_set_limit && !otherCampaign"
				v-model="experiment"
				:copies="baseCopies"
				:person-for="personFor"
				:design="design"
				:has-edits="selected.some(email => !!overrides[email])"
				:disabled="locked"
				:footer="prepared?.footer"
				@pending="experimentPending = $event" />
			<template v-if="!prepared">
				<p v-if="experiment && !tracking">
					此批只比较回复。要比较打开和点击，请选用图文模板并勾选「记录打开和点击」。
				</p>
				<n-checkbox
					v-model:checked="batchReviewed"
					:disabled="
						locked || experimentPending || !selected.length || !!countText || !!textEditor?.chosen
					">
					我已核对本批 {{ selected.length }} 位收件人和邮件内容。
				</n-checkbox>
				<div class="mt-12px">
					<p v-if="reviewTip" class="mb-8px" role="status">{{ reviewTip }}</p>
					<n-button
						type="primary"
						:disabled="!canPreview"
						:loading="stage === 'preview'"
						@click="preview"
						>预览并审核邮件</n-button
					>
				</div>
			</template>
			<n-card v-else size="small" class="mt-16px" title="3 · 核对本次发送内容">
				<p ref="reviewStart" tabindex="-1" class="review-start">
					本次共 {{ prepared.recipients.length }} 封 · 名单 #{{
						(prepared.review_ids ?? [prepared.review_id]).join('、#')
					}}
				</p>
				<p v-if="prepared.resume_only" role="status">
					本次仅续发未提交的收件人，不重发已尝试的地址。
				</p>
				<n-alert v-if="reason" type="warning" role="status" class="mb-12px">{{ reason }}</n-alert>
				<div v-if="prepared.missing_subscriptions?.length" class="mb-12px">
					<details class="my-8px">
						<summary>查看未订阅邮箱（{{ prepared.missing_subscriptions.length }}）</summary>
						<ul class="addresses">
							<li v-for="index in prepared.missing_subscriptions" :key="index">
								{{ prepared.recipients[index] }}
							</li>
						</ul>
					</details>
					<n-button
						v-if="prepared.missing_subscriptions.length < prepared.recipients.length"
						size="small"
						:disabled="disabled || stage !== 'idle'"
						@click="keepSubscribers"
						>只保留已订阅的
						{{ prepared.recipients.length - prepared.missing_subscriptions.length }} 人</n-button
					>
					<p>名单变化后需重新核对和分版。原有客户资料会保留。</p>
				</div>
				<p v-if="prepared.channel === 'directmail'">
					DirectMail 订阅邮件 · 发件人 {{ prepared.directmail_from }} · 回复至
					{{ prepared.reply_to }}
				</p>
				<p v-if="prepared.stop_at">
					截止于 {{ inZone(prepared.stop_at, timing.zone) }}，剩余邮件不补发。
				</p>
				<p v-if="prepared.tracking" class="tracking-option">
					本批启用打开记录。<span v-if="prepared.tracked_slots?.length"
						>共 {{ destinations.length }} 个链接，其中
						{{ prepared.tracked_slots.length }} 个记录点击。</span
					>
					<span v-else>本批没有可记录点击的链接。</span>
					发送后可在「谁打开 / 谁点击」查看。
				</p>
				<p v-if="repeatCount" class="repeat-note" role="status">
					本次将再次发送给 {{ repeatCount }} 位客户。上次发送时间按北京时间显示。
				</p>
				<section v-if="prepared.send_at" class="time-lines" aria-label="核对定时时间">
					<strong>定时发送 · {{ prepared.recipients.length }} 封</strong>
					<div v-for="line in times(prepared.send_at, timing.zone)" :key="line">{{ line }}</div>
					<small>请在预览后 10 分钟内、距发送至少 1 分钟时确认。到时会再次核对额度和收件人。</small>
					<p v-if="scheduleWarning">{{ scheduleWarning }}请返回修改。</p>
				</section>
				<p v-else-if="stage !== 'sending'" class="text-secondary">
					首次发送须在预览后 10 分钟内确认，截止
					{{
						new Date(prepared.expires_at * 1000).toLocaleTimeString()
					}}。请保持本页打开。到可发送时间后若中断满 1 小时，需重新审核余件。
				</p>
				<section
					v-if="reviewCopy"
					class="review-sample layout-review"
					:aria-label="prepared.design ? '图文邮件预览' : '邮件内容预览'">
					<label>
						选择预览收件人
						<select v-model="reviewAddress" class="choose-copy" aria-label="选择预览收件人">
							<option v-for="(email, i) in prepared.recipients" :key="email" :value="email">
								{{ i + 1 }} · {{ email }}
							</option>
						</select>
					</label>
					<strong
						>收件人 · <bdi>{{ reviewAddress }}</bdi></strong
					>
					<span v-if="contactLabel(reviewAddress)" class="contact-detail">{{
						contactLabel(reviewAddress)
					}}</span>
					<span v-if="prior.has(reviewAddress)" class="sent-mark">{{
						prior.get(reviewAddress)
					}}</span>
					<h4>{{ reviewCopy.subject }}</h4>
					<pre v-if="!prepared.design" dir="auto">{{ reviewCopy.body }}</pre>
					<template v-else>
						<div class="layout-actions">
							<strong>整批使用同一套排版</strong>
							<n-button v-if="externalImages.length" size="small" @click="showMedia = !showMedia">
								{{ showMedia ? '隐藏图片' : '显示图片' }}
							</n-button>
						</div>
						<p v-if="externalImages.length && !showMedia">
							点「显示图片」会访问图片所在的网站。对方邮箱可能需手动加载图片。
						</p>
						<DesignPreview
							interactive
							:design="prepared.design"
							:body="reviewCopy.body"
							:media="showMedia" />
						<div v-if="destinations.length" class="review-links">
							<strong>请核对按钮和视频打开的地址</strong>
							<p v-for="(block, i) in destinations" :key="i">
								<strong v-if="prepared.tracking"
									>{{ block.tracked ? '记录点击' : '不记录点击' }} ·
								</strong>
								{{ block.text }} · <bdi>{{ block.href }}</bdi>
							</p>
						</div>
						<details v-if="externalImages.length">
							<summary>查看图片来源</summary>
							<p v-for="(src, i) in externalImages" :key="i">
								<bdi>{{ src }}</bdi>
							</p>
						</details>
					</template>
				</section>
				<div v-if="prepared.personalized" class="personal-review" aria-label="逐封最终内容">
					<article v-for="(item, i) in prepared.personalized" :key="item.recipient">
						<strong
							>{{ i + 1 }} · <span v-if="prepared.variants">{{ prepared.variants[i] }} 版 · </span
							>{{ item.recipient }}</strong
						>
						<span v-if="prior.has(item.recipient)" class="sent-mark">{{
							prior.get(item.recipient)
						}}</span>
						<h4>{{ item.subject }}</h4>
						<pre>{{ item.body }}</pre>
					</article>
				</div>
				<template v-else>
					<ul class="addresses my-12px" aria-label="已审核收件人">
						<li v-for="email in prepared.recipients" :key="email">
							{{ email }}
							<span v-if="prior.has(email)" class="sent-mark">{{ prior.get(email) }}</span>
						</li>
					</ul>
				</template>
				<small v-if="prepared.personalized">每封邮件都会附上以下签名和独立退订链接。</small>
				<pre class="signature">{{ prepared.footer }}</pre>
				<p v-if="prepared.interval_seconds && prepared.recipients.length > 1" class="mt-12px">
					每封至少间隔 {{ prepared.interval_seconds }} 秒。仅等待间隔约需
					{{ Math.ceil(minimumSeconds / 60) }} 分钟。
					<strong v-if="exceedsWindow"
						>预计超过所选截止时间，未提交的邮件会停止。请调整时间或分批审核。</strong
					>
				</p>
				<AmandaBounceNotice :count="status?.bounce_24h" :direct="direct" />
				<p v-if="stage === 'scheduling'" role="status">正在保存定时发送，请稍候…</p>
				<n-flex v-else-if="stage === 'sending'" class="mt-16px" align="center">
					<span v-if="retryNumber" role="status">
						已受理 {{ acceptedCount }} 封。正在重新核对发送设置（第 {{ retryNumber }} /
						{{ retryDelays.length }} 次）<template v-if="waiting"
							>，还需等待 {{ waiting }} 秒</template
						>。请保持本页打开，已提交的邮件不会重发。
					</span>
					<span v-else-if="waiting" role="status"
						>已受理 {{ acceptedCount }} 封，<template v-if="skippedCount"
							>已跳过无效地址 {{ skippedCount }} 个，</template
						><template v-if="rejectedCount">已拒收 {{ rejectedCount }} 封，</template>共
						{{ prepared.recipients.length }} 封。约
						{{ waiting }} 秒后核对下一封，请保持本页打开。</span
					>
					<span v-else-if="checkingNext" role="status">
						已受理 {{ acceptedCount }} 封，正在核对下一封的发送设置。
					</span>
					<span v-else role="status"
						>正在提交第 {{ sendingPosition }} 封，共
						{{ prepared.recipients.length }} 封。请保持本页打开。</span
					>
					<n-button :disabled="stopping" @click="stopping = true">{{
						stopping ? '正在停止' : '停止发送余件'
					}}</n-button>
				</n-flex>
				<template v-else>
					<n-checkbox
						v-model:checked="approved"
						:disabled="!!reason || confirming || disabled"
						class="mt-16px">
						我已核对最终收件名单、发件主体、地址、正文及退订信息。
					</n-checkbox>
					<p v-if="initialWait" role="status">
						上一封刚提交，还需等待 {{ initialWait }} 秒。倒计时结束后请手动确认发送。
					</p>
					<n-alert v-if="confirming && prepared.send_at" type="warning" class="mt-12px">
						确认后，{{ direct ? 'DirectMail' : 'Amanda' }}
						将在以下时间开始发送。关闭页面仍会执行，等待发送时可从「定时发送记录」取消。
						<div v-for="line in times(prepared.send_at, timing.zone)" :key="line">{{ line }}</div>
					</n-alert>
					<n-alert v-else-if="confirming" type="warning" class="mt-12px"
						>确认后将立即由
						{{ direct ? prepared.directmail_from : prepared.sender }}
						逐封发送。请保持页面开启，刷新或关闭将停止后续发送，已提交的邮件无法撤回。</n-alert
					>
					<n-flex class="mt-12px">
						<n-button @click="edit">返回修改</n-button>
						<n-button
							v-if="!confirming"
							type="primary"
							:disabled="disabled || !!reason || !approved"
							@click="confirm"
							>审核通过，进入发送确认</n-button
						>
						<n-button
							v-else-if="prepared.send_at"
							type="primary"
							:disabled="disabled || !!reason || !approved || !!scheduleWarning"
							@click="schedule">
							确认定时发送 {{ prepared.recipients.length }} 封
						</n-button>
						<n-button
							v-else
							type="primary"
							:disabled="disabled || !!reason || !approved || !!initialWait"
							@click="send">
							确认用 {{ direct ? 'DirectMail' : 'Amanda' }} 发送 {{ prepared.recipients.length }} 封
						</n-button>
					</n-flex>
				</template>
			</n-card>
			<section v-if="identity.receipts.length || attempts.length" class="mt-16px">
				<strong>回执 · 受理不代表收件人已收到</strong>
				<ul aria-live="polite">
					<li v-for="row in identity.receipts" :key="row.reference">
						<bdi>{{ row.recipient }}</bdi> ·
						<strong v-if="row.failure_reason">{{ receiptLabel(row) }}</strong>
						<strong v-else-if="row.bounce_reason">已退信 · {{ bounceLabel(row) }}</strong>
						<template v-else
							>{{ receiptLabel(row) }}{{ row.state === 'accepted' ? '，未见退信' : '' }}</template
						>
						<span v-if="row.replied_at"> · 已回复</span>
						· {{ row.reference }}
					</li>
					<li v-for="row in attempts" :key="row.recipient">
						{{ row.recipient }} ·
						{{ row.result ? receiptLabel(row.result) : row.pending ? '正在提交' : '结果待核实' }}
						<strong v-if="row.result && ordinaryBounce(row.result)">
							· 已退信 · {{ bounceLabel(row.result) }}
						</strong>
						{{ row.result?.reference }}
					</li>
				</ul>
			</section>
		</template>
		<n-modal
			:show="!!sample"
			preset="card"
			title="草稿预览"
			:style="{ width: 'min(640px, calc(100vw - 24px))' }"
			@after-leave="afterPreview"
			@update:show="
				value => {
					if (!value) sample = undefined
				}
			">
			<section v-if="sample" class="recipient-sample" aria-label="客户邮件草稿">
				<strong
					>收件人 · <bdi>{{ sample.recipient }}</bdi></strong
				>
				<span v-if="sample.contact || sample.company" class="preview-person">
					{{ [sample.contact, sample.company].filter(Boolean).join(' · ') }}
				</span>
				<span v-if="identity" class="preview-sender">
					发件人 · {{ identity.display_name }} &lt;{{
						direct ? identity.directmail_from : identity.sender
					}}&gt;<br />
					回复至 · {{ identity.reply_to }}
				</span>
				<p v-if="sample.pending" class="template-candidate" role="status">
					模板预览，尚未套用。{{
						sample.hasEdit ? '此人已有独立文案，套用模板会保留其原文。' : '套用后才会保存到草稿。'
					}}
				</p>
				<small v-else
					>仅预览，勾选状态不变。{{ sample.hasEdit ? '正在查看此人的独立文案。' : '' }}</small
				>
				<small>邮件标题</small>
				<h4>{{ sample.subject || '尚未填写邮件标题' }}</h4>
				<template v-if="sample.design">
					<div
						v-if="sample.design.blocks.some(b => b.src?.startsWith('https://'))"
						class="layout-actions">
						<small>显示图片会访问图片所在的网站。</small>
						<n-button size="small" @click="sampleMedia = !sampleMedia">{{
							sampleMedia ? '隐藏图片' : '显示图片'
						}}</n-button>
					</div>
					<DesignPreview :design="sample.design" :body="sample.body" :media="sampleMedia" />
					<div v-if="sample.design.blocks.some(b => b.href)" class="review-links">
						<strong>按钮和链接</strong>
						<p v-for="(b, i) in sample.design.blocks.filter(block => block.href)" :key="i">
							{{ b.text }} · {{ b.href }}
						</p>
					</div>
				</template>
				<pre v-else-if="sample.body" dir="auto">{{ sample.body }}</pre>
				<p v-else>还没写正文。可以先写一份草稿，或套用邮件模板。</p>
				<div v-if="identity" class="preview-signature">
					{{ identity.company }}<br />{{ identity.postal_address }}<br />
					Food-grade N2O · For culinary use only · 21+<br />
					Do not inhale.<br />
					To stop receiving these emails, reply "unsubscribe" or use this link:<br />
					<small>正式发送时将附上此人的专属退订链接。</small>
				</div>
			</section>
			<template #footer>
				<n-flex justify="end">
					<n-button @click="sample = undefined">关闭预览</n-button>
					<n-button
						v-if="sample?.pending"
						type="primary"
						:disabled="locked || !textEditor?.proposal"
						@click="applySample">
						{{ subject || body ? '替换共用草稿并编辑' : '套用模板并编辑' }}
					</n-button>
					<n-button v-else type="primary" @click="writeAfterPreview">去写邮件</n-button>
				</n-flex>
			</template>
		</n-modal>
	</n-card>
</template>

<script setup lang="ts">
import AmandaWriter from './AmandaWriter.vue'
import AmandaPace from './AmandaPace.vue'
import AmandaBounceNotice from './AmandaBounceNotice.vue'
import AmandaSchedules from './AmandaSchedules.vue'
import AmandaEngagement from './AmandaEngagement.vue'
import {
	zones,
	times,
	initialTime,
	resolveStop,
	inZone,
	resolveTime,
	validSendAt,
	readSchedules,
} from '../amanda-schedule'
import DesignPreview from '@/views/mail-design/DesignPreview.vue'
import type { MailDesign } from '@/views/mail-design/design'
import AmandaExperiment from './AmandaExperiment.vue'
import type { AmandaExperimentPlan } from '../amanda-experiment'
import AmandaTextEditor from './AmandaTextEditor.vue'
import { incompleteFields } from '../merge-copy'
import {
	batchEditor,
	isSummary,
	readBatch,
	type BatchSummary,
	type BatchText,
} from '../batch-draft'
import ComposeDraft from './ComposeDraft.vue'
import { matchHistory, sentLabel, type HistoryEntry } from '../send-history'
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, useRoute } from 'vue-router'
import { useUserStore } from '@/store'
import {
	NoAccess,
	requestHealth,
	ReviewRefused,
	StatusReadUnavailable,
} from '@/views/overview/mail-health'
import {
	type AmandaInput,
	type ContactInfo,
	type PersonalCopy,
	personalizeText,
	personalizeSubject,
	cleanField,
	hasFields,
	type AmandaLookup,
	type AmandaStatus,
	type AmandaReceipt,
	type PaceChange,
	bounceLabel,
	ordinaryRejection,
	ordinaryBounce,
	parseInterval,
	type AmandaPreview,
	batchCapacity,
	canRepeat,
	fitsDesignRequest,
	receiptLabel,
	skipInvalid,
	hold,
	matchesReceipt,
	maxBatchSize,
	parseBatchCount,
	parseDailyLimit,
	readStatus,
	readPreview,
} from '../amanda'

const props = defineProps<{
	initialStatus?: AmandaStatus
	reviewId?: number
	reviewIds?: number[]
	expectedRecipients: string[]
	contacts?: Record<string, ContactInfo>
	disabled: boolean
	otherCampaign: boolean
}>()
const emit = defineEmits<{ busy: [value: boolean]; selection: [value: string[]] }>()
const user = useUserStore()
const stage = ref<
	'idle' | 'loading' | 'preview' | 'sending' | 'scheduling' | 'pace' | 'limit' | 'saving'
>('idle')
const status = ref<AmandaStatus | null>(null)
const prepared = ref<AmandaPreview | null>(null)
const sample = ref<
	PersonalCopy & {
		design?: MailDesign
		contact?: string
		company?: string
		pending: boolean
		hasEdit: boolean
	}
>()
const sampleMedia = ref(false)
const commonEditor = ref<InstanceType<typeof ComposeDraft>>()
const textEditor = ref<InstanceType<typeof AmandaTextEditor>>()
const savingDraft = ref(false)
const savedMessage = ref('')
const reviewAddress = ref('')
const reviewCopy = computed(() => {
	const batch = prepared.value
	if (!batch?.recipients.includes(reviewAddress.value)) return
	return batch.personalized
		? batch.personalized.find(row => row.recipient === reviewAddress.value)
		: batch
})
const showMedia = ref(false)
watch(
	prepared,
	value => {
		reviewAddress.value = value?.recipients[0] ?? ''
		sample.value = undefined
		showMedia.value = false
	},
	{ flush: 'sync' }
)
watch(
	reviewAddress,
	() => {
		showMedia.value = false
	},
	{ flush: 'sync' }
)
const destinations = computed(() => {
	const batch = prepared.value
	return (
		batch?.design?.blocks.flatMap((block, index) =>
			block.href
				? [{ text: block.text, href: block.href, tracked: batch.tracked_slots?.includes(index) }]
				: []
		) ?? []
	)
})
const externalImages = computed(
	() =>
		prepared.value?.design?.blocks.flatMap(block =>
			block.src?.startsWith('https://') ? [block.src] : []
		) ?? []
)
const identity = computed(() => prepared.value ?? status.value)
const message = ref('')
const selected = ref<string[]>([])
const reopened = ref<BatchSummary>()
const recent = ref<BatchSummary[]>()
const resumedAddresses = ref<string[]>([])
const activeId = computed(() => props.reviewId ?? reopened.value?.review_ids[0])
const eligible = computed(() =>
	reopened.value ? resumedAddresses.value : props.expectedRecipients
)
type DraftLetter = { subject: string; body: string; design?: MailDesign }
const shared = ref<DraftLetter>({ subject: '', body: '' })
const local = ref<DraftLetter>()
let localLetterTouched = false
const design = computed({
	get: () => (local.value ?? shared.value).design,
	set: (value: MailDesign | undefined) => {
		if (local.value) localLetterTouched = true
		;(local.value ?? shared.value).design = value
	},
})
const subject = computed({
	get: () => (local.value ?? shared.value).subject,
	set: (value: string) => {
		if (local.value) localLetterTouched = true
		;(local.value ?? shared.value).subject = value
	},
})
const body = computed({
	get: () => (local.value ?? shared.value).body,
	set: (value: string) => {
		if (local.value) localLetterTouched = true
		;(local.value ?? shared.value).body = value
	},
})
const restored = ref(false)
const draftNote = ref('')
const draftProblem = ref(false)
const saveNote = computed(() => {
	if (activeId.value) {
		if (draftProblem.value) return draftNote.value
		if (savedMessage.value) return savedMessage.value
		if (draftNote.value === '已恢复加密名单草稿') return '已恢复上次保存的标题、称呼、正文和排版。'
		return '名单 #' + activeId.value + ' · ' + draftNote.value
	}
	return (
		commonEditor.value?.problem ||
		savedMessage.value ||
		commonEditor.value?.status ||
		'正在读取草稿…'
	)
})
const savedProfiles = ref<Record<string, ContactInfo>>({})
function personFor(address: string) {
	const key = address.toLowerCase()
	const current = reopened.value ? undefined : props.contacts?.[key]
	const stored = savedProfiles.value[key]
	if (!current && !stored) return undefined
	return {
		contact: current?.contact || stored?.contact || '',
		company: current?.company || stored?.company || '',
	}
}
function contactLabel(address: string) {
	const person = personFor(address)
	return [cleanField(person?.contact), cleanField(person?.company)].filter(Boolean).join(' · ')
}
let editor: ReturnType<typeof batchEditor> | undefined
function restoreShared(value: DraftLetter) {
	shared.value = { subject: value.subject, body: value.body, design: value.design }
	// A slow common-draft read may finish after the list opens. It may only
	// initialize an untouched, empty list and must never replace a restored one.
	if (
		local.value &&
		!restored.value &&
		!local.value.subject &&
		!local.value.body &&
		!local.value.design &&
		!overridesCount.value &&
		!prepared.value &&
		!localLetterTouched
	)
		local.value = { ...shared.value }
}
const batchReviewed = ref(false)
// Consent applies to one batch only. Never persist it with a saved or shared draft.
const tracking = ref(false)
const direct = ref(false)
const experiment = ref<AmandaExperimentPlan>()
const experimentPending = ref(false)
const experimentActive = computed(() => !!experiment.value || experimentPending.value)
const stopTime = ref('')
watch(
	[selected, design, () => status.value?.tracking_available],
	() => {
		tracking.value = false
	},
	{ flush: 'sync', deep: true }
)
const overrides = ref<Record<string, PersonalCopy>>({})
const fieldMode = ref(false)
const cursor = ref(0)
const overridesCount = computed(() => Object.keys(overrides.value).length)
const personal = computed(
	() => fieldMode.value || hasFields(subject.value + body.value) || overridesCount.value > 0
)
function applyAI(copy: { subject: string; body: string }) {
	if (locked.value || props.otherCampaign) return
	overrides.value = {}
	cursor.value = 0
	subject.value = copy.subject
	body.value = copy.body
	fieldMode.value = true
	batchReviewed.value = false
}
function applyIndividual(copy: { subject: string; body: string }) {
	const recipient = current.value?.recipient
	if (!recipient || locked.value || props.otherCampaign) return
	const person = personFor(recipient)
	overrides.value[recipient] = {
		recipient,
		subject: personalizeSubject(copy.subject, person, copy.body).trim(),
		body: personalizeText(copy.body, person).replace(/\r\n?/g, '\n').trim(),
	}
	batchReviewed.value = false
}
function makeCopy(recipient: string, person?: ContactInfo, draft?: DraftLetter): PersonalCopy {
	const sourceBody = draft?.body ?? body.value
	return {
		recipient,
		subject: personalizeSubject(draft?.subject || subject.value, person, sourceBody).trim(),
		body: personalizeText(sourceBody, person).replace(/\r\n?/g, '\n').trim(),
	}
}
const copies = computed<PersonalCopy[]>(() =>
	personal.value
		? selected.value.map(
				recipient => overrides.value[recipient] ?? makeCopy(recipient, personFor(recipient))
			)
		: []
)
const current = computed(() => copies.value[cursor.value])
const baseCopies = computed(() =>
	personal.value ? copies.value : selected.value.map(email => makeCopy(email, personFor(email)))
)
const reviewStart = ref<HTMLElement>()
const composeStart = ref<HTMLElement>()
function goToEditor() {
	if (locked.value || props.otherCampaign) return
	composeStart.value?.scrollIntoView({ block: 'start' })
	composeStart.value?.focus({ preventScroll: true })
}
function previewRecipient(email: string, person?: ContactInfo) {
	if (!email || locked.value || props.otherCampaign || !user.isLogin || !user.login.token) return
	const key = email.toLowerCase()
	const actual = activeId.value
		? eligible.value.find(address => address.toLowerCase() === key)
		: undefined
	// A local sheet row can be previewed before selection. Only a member of
	// this saved list can use an individual edit from its encrypted draft.
	if (reopened.value && !actual) return
	const candidate = textEditor.value?.proposal
	const info = actual ? personFor(actual) : person
	const edit =
		actual &&
		(experiment.value?.copies.find(c => c.recipient === actual) ?? overrides.value[actual])
	const copy = (!candidate && edit) || makeCopy(actual || email, info, candidate)
	sampleMedia.value = false
	sample.value = {
		pending: !!candidate,
		hasEdit: !!edit,
		contact: info?.contact,
		company: info?.company,
		design: candidate ? candidate.design : design.value,
		recipient: copy.recipient,
		subject: copy.subject.trim(),
		body: copy.body.replace(/\r\n?/g, '\n').trim(),
	}
}
function applySample() {
	if (!sample.value?.pending || locked.value || !textEditor.value?.proposal) return
	textEditor.value.accept()
	writeAfterPreview()
}
function previewFromList(event: Event) {
	const select = event.currentTarget as HTMLSelectElement
	previewRecipient(select.value)
	select.value = ''
}
let returnToEditor = false
function writeAfterPreview() {
	returnToEditor = true
	sample.value = undefined
}
function afterPreview() {
	if (returnToEditor && !sample.value) goToEditor()
	returnToEditor = false
}
const engagement = ref<InstanceType<typeof AmandaEngagement>>()
defineExpose({
	goToEditor,
	previewRecipient,
	historyReady: computed(() => !!engagement.value && !props.disabled && !working.value),
	showHistory: () => engagement.value?.show(),
})
const coverage = computed(() => {
	if (!selected.value.length || !hasFields(subject.value + body.value)) return ''
	const addresses = selected.value.filter(email => !overrides.value[email])
	if (!addresses.length) return ''
	let missingNames = 0,
		missingCompanies = 0
	for (const address of addresses) {
		const info = personFor(address)
		if (!cleanField(info?.contact)) missingNames++
		if (!cleanField(info?.company)) missingCompanies++
	}
	const text = subject.value + body.value
	const parts = []
	if (/\{\{\s*contact\s*\}\}/i.test(text) && missingNames) parts.push(missingNames + ' 人缺联系人')
	if (/\{\{\s*company\s*\}\}/i.test(text) && missingCompanies)
		parts.push(missingCompanies + ' 人缺公司')
	return parts.length
		? parts.join('，') + '。缺姓名时自动用公司全名，请逐封查看。'
		: '已按名单自动填写。下方可以单独改一封。'
})
const currentDetail = computed(() => {
	const address = current.value?.recipient
	if (!address) return ''
	const info = personFor(address)
	return [cleanField(info?.contact) || '无联系人', cleanField(info?.company) || '无公司'].join(
		' · '
	)
})
function revise(field: 'subject' | 'body', value: string) {
	const row = current.value
	if (!row || locked.value) return
	overrides.value[row.recipient] = { ...row, [field]: value }
}
function undoCopy() {
	if (current.value && !locked.value) delete overrides.value[current.value.recipient]
}
const finalCopies = computed(() =>
	(experiment.value?.copies ?? copies.value).map(row => ({
		recipient: row.recipient,
		subject: row.subject.trim(),
		body: row.body.replace(/\r\n?/g, '\n').trim(),
	}))
)
const copyError = computed(() => {
	if (incompleteFields(personalizeText(subject.value + '\n' + body.value)))
		return '共用文案里还有没填好的字段，请删掉后重新插入。'
	if (!fitsDesignRequest(input.value))
		return '图文和名单内容合起来太大，请减少图片、缩短正文或分批审核。'
	if (!personal.value && !experiment.value) return ''
	const bytes = new TextEncoder()
	const invalid = finalCopies.value.findIndex(
		item =>
			!item.subject ||
			!item.body ||
			Array.from(item.subject).length > 160 ||
			/[\r\n]/.test(item.subject) ||
			bytes.encode(item.body).length > 32000 ||
			incompleteFields(item.subject + item.body)
	)
	if (invalid !== -1) return '请检查第 ' + (invalid + 1) + ' 封的主题、正文长度和未填写的变量。'
	const escaped = JSON.stringify(finalCopies.value).replace(/[<>&\u2028\u2029]/g, '______')
	if (bytes.encode(escaped).length > 768 * 1024)
		return '逐封内容合计超过 768 KiB，请缩短正文或分批审核。'
	return ''
})
watch(
	selected,
	() => {
		emit('selection', [...selected.value])
		cursor.value = 0
	},
	{ deep: true, flush: 'sync' }
)
const countText = ref('')
const approved = ref(false)
const confirming = ref(false)
const stopping = ref(false)
const needsRefresh = ref(false)
type Attempt = { recipient: string; pending: boolean; result?: AmandaReceipt }
const attempts = ref<Attempt[]>([])
const refreshedAttempts = ref(false)
const sendingPosition = ref(0)
const acceptedCount = ref(0)
const skippedCount = ref(0)
const rejectedCount = ref(0)
const resumeOnly = ref(false)
const checkpoint = ref<{
	remaining: string[]
	attempted: number
	tracked: boolean
	direct: boolean
}>()
// A broken HTTP response does not prove the provider never saw the message.
const unresolved = ref(new Set<string>())

// Only the saved selection is eligible, never the whole imported sheet. Freeze the
// offer between reviews so a new receipt cannot move the current send's cursor.
function updateCheckpoint(selection: string[], snapshot?: AmandaInput) {
	const receipts = status.value?.receipts ?? []
	const seen = new Set([
		...unresolved.value,
		...receipts.map(row => row.recipient),
		...attempts.value.map(row => row.recipient),
	])
	// A quota/receipt refresh must not silently unlock an explicit resume or let
	// another device expand the selection beyond the scope the owner chose.
	if (resumeOnly.value && !snapshot) {
		const previous = checkpoint.value
		if (!previous || !seen.size) throw new Error('Missing resume checkpoint')
		const scope = new Set(previous.remaining)
		checkpoint.value = {
			...previous,
			attempted: seen.size,
			remaining: selection.filter(email => scope.has(email) && !seen.has(email)),
		}
		return
	}
	const last = receipts.at(-1)
	checkpoint.value = seen.size
		? {
				remaining: selection.filter(email => !seen.has(email)),
				attempted: seen.size,
				tracked: snapshot ? !!snapshot.tracking : !!last?.tracking,
				direct: (snapshot ?? last)?.channel === 'directmail',
			}
		: undefined
}

async function selectUnsubmitted() {
	const plan = checkpoint.value
	if (!plan?.remaining.length || props.disabled || working.value || resumeOnly.value) return
	// A stopped page must reconcile marks and receipts first. Never apply a
	// stale button to a different list or a changed scope after an async read.
	const key = JSON.stringify(lookup.value)
	if (needsRefresh.value) await refresh()
	if (
		locked.value ||
		draftProblem.value ||
		!status.value?.can_set_limit ||
		!checkpoint.value ||
		key !== JSON.stringify(lookup.value)
	)
		return
	if (JSON.stringify(plan) !== JSON.stringify(checkpoint.value)) {
		message.value = '回执或名单有变化，请重新核对续发人数。'
		return
	}
	if (plan.direct && !status.value.directmail_ready) {
		message.value = '原批次使用 DirectMail。请先检查发信设置，不会改用 Amanda 发送。'
		return
	}
	countText.value = ''
	resumeOnly.value = true
	direct.value = plan.direct
	selected.value = [...plan.remaining]
	tracking.value = plan.tracked && !!design.value && !!status.value.tracking_available
	message.value = ''
}

function leaveResume() {
	if (locked.value) return
	resumeOnly.value = false
	tracking.value = false
}

const blocked = computed(() => {
	const map = new Map<string, string>()
	if (resumeOnly.value) {
		const permitted = new Set(checkpoint.value?.remaining)
		for (const email of eligible.value)
			if (!permitted.has(email)) map.set(email, '不在本次续发范围')
	}
	for (const email of unresolved.value) map.set(email, '请核实回执')
	for (const row of status.value?.receipts ?? [])
		if (!canRepeat(row))
			map.set(row.recipient, row.state === 'accepted' ? '请核实回执' : receiptLabel(row))
	return map
})
// Draft evidence follows eligible order. The final preview follows the
// owner's selection order, which need not be the same.
const draftTimes = ref<number[]>([])
const priorTimes = computed(() => {
	const times = new Map<string, number>()
	function record(email: string, at?: number) {
		if (at && at > (times.get(email) ?? 0)) times.set(email, at)
	}
	eligible.value.forEach((email, i) => record(email, draftTimes.value[i]))
	for (const receipt of status.value?.receipts ?? []) {
		if (canRepeat(receipt)) record(receipt.recipient, receipt.sent_at)
	}
	const preview = prepared.value
	preview?.recipients.forEach((email, i) => record(email, preview.last_sent_at?.[i]))
	return times
})
// A new review has no receipts of its own. Link prior outcomes by the saved
// address and timestamp, never by row number or by a previous list's selection.
const history = ref(new Map<string, HistoryEntry>())
const historyNotice = ref('')
watch(
	[status, eligible, draftTimes, () => user.login.token],
	async ([st, addresses, times, token], _, cleanup) => {
		history.value = new Map()
		historyNotice.value = ''
		if (!reopened.value || !st?.can_set_limit || !times.some(Boolean) || !token || !user.isLogin)
			return
		const task = new AbortController()
		cleanup(() => task.abort())
		const timer = window.setTimeout(() => task.abort(), 15000)
		historyNotice.value = '正在核对上次退信…'
		try {
			const data = await requestHealth('amanda_send_index', {}, token, task.signal)
			const keys = addresses.map(email => email.toLowerCase())
			const result = await matchHistory(data, keys, task.signal)
			if (st !== status.value || token !== user.login.token || addresses !== eligible.value) return
			history.value = result.sent
			historyNotice.value = ''
		} catch {
			if (st === status.value && token === user.login.token && addresses === eligible.value)
				historyNotice.value = '暂时查不到退信原因，请点击「刷新额度和回执」重试。'
		} finally {
			window.clearTimeout(timer)
		}
	}
)
function latest(email: string) {
	const row = history.value.get(email.toLowerCase())
	return row && row.sent_at === priorTimes.value.get(email) ? row : undefined
}
const prior = computed(() => {
	const times = priorTimes.value
	const receipts = new Map(
		(status.value?.receipts ?? [])
			.filter(row => row.sent_at && row.sent_at === times.get(row.recipient))
			.map(row => [row.recipient, row])
	)
	return new Map(
		Array.from(times, ([email, at]) => {
			const row = latest(email)
			return [email, sentLabel(at, row?.pending, row?.bounce_reason ? row : receipts.get(email))]
		})
	)
})
const repeatCount = computed(() => selected.value.filter(email => prior.value.has(email)).length)
const lookup = computed<AmandaLookup>(() => {
	if (props.otherCampaign || !activeId.value) return { review_id: 0 }
	const ids = props.reviewIds ?? reopened.value?.review_ids
	return {
		review_id: activeId.value,
		...(ids === undefined ? {} : { review_ids: [...ids] }),
	}
})
const capacity = computed(() => batchCapacity(lookup.value))
const available = computed(() => eligible.value.filter(email => !blocked.value.has(email)))
const retryOptions = computed(() =>
	[
		{ reason: 'ali_frequency', label: '限频' },
		{ reason: 'ali_spam', label: '反垃圾拦截' },
	]
		.map(option => ({
			...option,
			addresses: available.value.filter(email => {
				const row = latest(email)
				return row?.bounce_reason === option.reason && !row.pending && !row.hard_bounce
			}),
		}))
		.filter(option => option.addresses.length)
)
function selectReason(reason: string) {
	if (locked.value || countText.value) return
	const option = retryOptions.value.find(item => item.reason === reason)
	if (option) selected.value = [...option.addresses]
}
const retryHint = computed(() => {
	if (
		!retryOptions.value.some(item => item.addresses.some(email => selected.value.includes(email)))
	)
		return ''
	if (status.value?.batch_paused) return '当前批量发送已暂停。仍可在名单下方逐封预览草稿。'
	if (direct.value || !timing.value.scheduled)
		return '已选客户有阿里拦截记录。核实处理后，请选 Amanda 商务邮件和定时发送。'
	return ''
})
const schedules = ref<InstanceType<typeof AmandaSchedules>>()
const timing = ref(initialTime())
const scheduleNotice = ref<HTMLElement>()
watch(message, value => {
	if (value && timing.value.scheduled)
		void nextTick(() => scheduleNotice.value?.scrollIntoView({ block: 'center' }))
})
const now = ref(Date.now() / 1000)
const waiting = ref(0)
const checkingNext = ref(false)
const retryNumber = ref(0)
const retryDelays = [5, 15, 30]
const initialWait = computed(() =>
	prepared.value && !prepared.value.send_at
		? Math.max(0, (prepared.value.next_send_at ?? 0) - Math.floor(now.value))
		: 0
)
const minimumSeconds = computed(
	() => (prepared.value?.interval_seconds ?? 0) * Math.max(0, selected.value.length - 1)
)
const exceedsWindow = computed(() => {
	const batch = prepared.value
	if (!batch?.send_at || !batch.stop_at) return false
	return Math.max(batch.send_at, batch.next_send_at || 0) + minimumSeconds.value >= batch.stop_at
})
const slotTime = computed<{ at?: number; error?: string }>(() =>
	timing.value.scheduled ? resolveTime(timing.value) : {}
)
const stopSlot = computed(() => resolveStop(timing.value, stopTime.value))
const scheduleWarning = computed(() => {
	if (stopSlot.value.error) return stopSlot.value.error
	if (!timing.value.scheduled) return ''
	if (!slotTime.value.at) return slotTime.value.error || '请重新选择发送时间。'
	return validSendAt(slotTime.value.at, now.value) ? '' : '请选择 1 分钟后、30 天内的发送时间。'
})
const futureDay = computed(
	() => !!slotTime.value.at && Math.floor(slotTime.value.at / 86400) > Math.floor(now.value / 86400)
)
const allowance = computed(
	() => (futureDay.value ? status.value?.daily_limit : status.value?.remaining) ?? 0
)
const withinLimit = computed(() =>
	available.value.slice(0, Math.min(capacity.value, allowance.value))
)
const targetCount = computed(() => parseBatchCount(countText.value, withinLimit.value.length))
const countHint = computed(() => {
	if (targetCount.value !== null) return '点击「按顺序选取」将替换当前选择，或清除输入后手动勾选。'
	if (parseBatchCount(countText.value, available.value.length) !== null)
		return futureDay.value
			? '超过当日上限，请减少人数或先调整每日上限。'
			: '超过今日剩余额度，请减少人数或先调整每日上限。当前选择未变动。'
	return '请输入 1 到 ' + available.value.length + ' 之间的整数。'
})
function selectFirst(count: number) {
	if (locked.value || count < 0 || count > withinLimit.value.length || !Number.isInteger(count))
		return
	selected.value = withinLimit.value.slice(0, count)
	countText.value = ''
}
function selectCount() {
	if (targetCount.value !== null) selectFirst(targetCount.value)
}
const reason = computed(() => {
	if (identity.value?.batch_paused || status.value?.batch_paused)
		return identity.value?.pause_reason || status.value?.pause_reason || '批量发送已暂停。'
	if (
		prepared.value &&
		direct.value &&
		(!prepared.value.enabled || !prepared.value.directmail_ready)
	)
		return prepared.value.block_reason || 'DirectMail 暂不可用。'
	if (!identity.value || !status.value) return '请先核对发件设置。'
	if (timing.value.scheduled) {
		if (prepared.value) return hold(prepared.value, selected.value.length)
		if (futureDay.value)
			return selected.value.length > allowance.value ? '超过定时发送当日上限，请减少勾选数量。' : ''
	}
	return hold(identity.value, selected.value.length) || hold(status.value, selected.value.length)
})
const working = computed(() => stage.value !== 'idle' || !!prepared.value || savingDraft.value)
const locked = computed(() => props.disabled || working.value || needsRefresh.value)
const input = computed<AmandaInput>(() => ({
	...lookup.value,
	...(resumeOnly.value ? { resume_only: true } : {}),
	...(slotTime.value.at ? { send_at: slotTime.value.at } : {}),
	...(stopSlot.value.at ? { stop_at: stopSlot.value.at } : {}),
	...(direct.value ? { channel: 'directmail' as const } : {}),
	...(experiment.value ? { variants: [...experiment.value.variants] } : {}),
	...(tracking.value && design.value && status.value?.tracking_available ? { tracking: true } : {}),
	recipients: [...selected.value],
	...(personal.value || experiment.value ? { personalized: finalCopies.value } : {}),
	subject: subject.value.trim(),
	body: body.value.replace(/\r\n?/g, '\n').trim(),
	batch_reviewed: batchReviewed.value,
	...(design.value ? { design: design.value } : {}),
}))
const bodyBytes = computed(() => new TextEncoder().encode(input.value.body).length)
const ready = computed(
	() =>
		!draftProblem.value &&
		!experimentPending.value &&
		!scheduleWarning.value &&
		!textEditor.value?.chosen &&
		!!user.isLogin &&
		!!user.login.token &&
		!!status.value &&
		!props.otherCampaign &&
		!!capacity.value &&
		!countText.value &&
		!!input.value.subject &&
		Array.from(input.value.subject).length <= 160 &&
		!/[\r\n]/.test(input.value.subject) &&
		!!input.value.body &&
		bodyBytes.value <= 32000 &&
		!copyError.value &&
		batchReviewed.value &&
		!!selected.value.length &&
		selected.value.length <= capacity.value &&
		new Set(selected.value.map(email => email.toLowerCase())).size === selected.value.length &&
		selected.value.every(email => eligible.value.includes(email) && !blocked.value.has(email))
)
const canPreview = computed(() => !locked.value && ready.value && !retryHint.value)
const reviewTip = computed(() => {
	if (locked.value || !selected.value.length || copyError.value) return ''
	if (draftProblem.value) return '请先处理上方草稿提示。'
	if (retryHint.value) return retryHint.value
	if (textEditor.value?.chosen) return '请先套用模板或取消选择，再审核。'
	if (scheduleWarning.value) return scheduleWarning.value
	if (countText.value) return '点「按顺序选取」确认人数，或清空输入框。'
	if (!subject.value.trim()) return '请填写邮件标题。'
	if (!body.value.trim()) return '请填写邮件正文。'
	return batchReviewed.value ? '' : '核对后勾选上方确认框。预览不会发信。'
})
let revision = 0
let controller: AbortController | undefined

watch(working, value => emit('busy', value), { flush: 'sync' })
watch(
	() => textEditor.value?.chosen,
	choice => {
		if (choice) batchReviewed.value = false
		if (sample.value?.pending) sample.value = undefined
	}
)
watch(
	[
		selected,
		subject,
		body,
		design,
		countText,
		personal,
		finalCopies,
		timing,
		resumeOnly,
		tracking,
		direct,
		experiment,
		experimentPending,
		stopTime,
	],
	() => {
		savedMessage.value = ''
		sample.value = undefined
		batchReviewed.value = false
		approved.value = false
		confirming.value = false
		if (stage.value === 'idle') prepared.value = null
	},
	{ flush: 'sync', deep: true }
)
watch(
	[
		() => props.reviewId,
		() => props.reviewIds?.join(','),
		() => props.expectedRecipients.join('\n'),
		() => props.otherCampaign,
		() => user.login.token,
		() => user.isLogin,
	],
	(next, previous) => {
		if (next[4] !== previous[4] || next[5] !== previous[5]) {
			shared.value = { subject: '', body: '' }
			unresolved.value.clear()
		}
		reopened.value = undefined
		reset()
	},
	{ flush: 'post' }
)

function draftText(): BatchText {
	// Reopened sheets no longer have local contact columns. Freeze the resolved
	// copies as independent edits so a missing column cannot change their text.
	const rows = new Map(Object.entries(overrides.value))
	if (hasFields(subject.value + body.value))
		for (const item of copies.value) rows.set(item.recipient, item)
	return {
		recipients: [...selected.value],
		subject: subject.value,
		body: body.value,
		individual: personal.value,
		...(design.value ? { design: design.value } : {}),
		copies: [...rows.values()],
	}
}
watch(
	[selected, subject, body, design, personal, overrides],
	() => {
		if (stage.value === 'idle' && !needsRefresh.value && !prepared.value) editor?.queue(draftText())
	},
	{ deep: true, flush: 'sync' }
)

async function saveDraft() {
	if (
		locked.value ||
		props.otherCampaign ||
		textEditor.value?.chosen ||
		!status.value?.can_set_limit ||
		draftProblem.value
	)
		return
	const id = revision
	savingDraft.value = true
	savedMessage.value = ''
	try {
		if (activeId.value) {
			const current = editor
			if (!current) return
			current.queue(draftText())
			if ((await current.flush()) && current === editor && !current.dirty && id === revision)
				savedMessage.value = '草稿已保存。可在「查看最近的名单草稿」继续编辑。'
		} else if ((await commonEditor.value?.saveNow()) && id === revision) {
			savedMessage.value = '共用草稿已保存。标题、称呼、正文和排版已保留，收件人请另存名单。'
		}
	} finally {
		savingDraft.value = false
	}
}
function onHidden() {
	if (document.hidden) void editor?.flush()
}
function onExit(e: BeforeUnloadEvent) {
	if (editor?.dirty) {
		void editor.flush()
		e.preventDefault()
		e.returnValue = ''
	}
}
const route = useRoute()
onBeforeRouteLeave(async to => {
	if (stage.value === 'scheduling') return false
	if (to.path !== '/mail-drafts') return
	if (stage.value === 'sending' || savingDraft.value) return false
	if (editor?.dirty) {
		const current = editor
		const saved = await current.flush()
		if (current !== editor) return false
		if (!saved || current.dirty)
			return window.confirm('名单草稿尚未保存。放弃本页修改并打开草稿箱？')
	}
})
async function enterComposer() {
	const target =
		route.name === 'Market' && route.query.mode === 'amanda' && !route.query.design
			? route.query.draft
			: undefined
	const data = await loadStatus(true, props.initialStatus)
	if (
		!target ||
		typeof target !== 'string' ||
		!data?.can_set_limit ||
		props.reviewId ||
		props.otherCampaign ||
		locked.value
	)
		return
	if (target !== 'common') {
		// Only resume an exact server-listed draft. A URL cannot supply addresses,
		// change selection, or create a new draft for an arbitrary review ID.
		const availableDrafts = await listDrafts()
		if (!availableDrafts || locked.value) return
		const match = availableDrafts.find((item: BatchSummary) => item.review_ids.join(',') === target)
		if (!match) {
			message.value = '这份草稿不在最近的名单中，请返回草稿箱重新选择。'
			return
		}
		await openDraft(match)
		if (!restored.value || !reopened.value) return
	}
	await nextTick()
	if (!locked.value && textEditor.value) goToEditor()
}
let clock: number | undefined
onMounted(() => {
	clock = window.setInterval(() => {
		if (timing.value.scheduled || prepared.value) now.value = Date.now() / 1000
	}, 1000)
	document.addEventListener('visibilitychange', onHidden)
	window.addEventListener('beforeunload', onExit)
	void enterComposer()
})
onUnmounted(() => {
	if (clock !== undefined) window.clearInterval(clock)
	revision++
	controller?.abort()
	editor?.leave()
	if (typeof document !== 'undefined') {
		document.removeEventListener('visibilitychange', onHidden)
		window.removeEventListener('beforeunload', onExit)
	}
})

const intervalNotice = '发送间隔已更新。未发送邮件。'
const resumedNotice = '本次暂停已解除。原批次不会续发，请重新审核。'
const savedNotice = '每日上限已更新。未发送邮件。'
// The first dispatch uses the signed approval expiry. Each subsequent deadline
// is relative to the server's next permitted time, never the client's clock.
const resumeGraceSeconds = 60 * 60
const canSetLimit = computed(
	() => status.value?.can_set_limit === true && status.value.custom_limit !== undefined
)
const limitText = ref('')
const limitConfirmed = ref(false)
const editingLimit = computed(() => stage.value === 'limit' || stage.value === 'saving')
const targetLimit = computed(() => parseDailyLimit(limitText.value))
const limitChanged = computed(
	() =>
		stage.value === 'limit' &&
		canSetLimit.value &&
		!props.disabled &&
		!prepared.value &&
		!needsRefresh.value &&
		targetLimit.value !== null &&
		targetLimit.value !== status.value?.custom_limit
)
watch(
	limitText,
	() => {
		limitConfirmed.value = false
	},
	{ flush: 'sync' }
)

function openLimit() {
	if (locked.value || !canSetLimit.value) return
	limitText.value = String(status.value?.custom_limit)
	limitConfirmed.value = false
	message.value = ''
	stage.value = 'limit'
}
function cancelLimit() {
	if (stage.value !== 'limit') return
	limitConfirmed.value = false
	stage.value = 'idle'
}
async function saveLimit() {
	if (!limitChanged.value || !limitConfirmed.value) return
	const version = ++revision
	const daily_limit = targetLimit.value
	stage.value = 'saving'
	limitConfirmed.value = false
	let saved = false
	try {
		saved = (await request('amanda_limit', { daily_limit, confirmed: true })) === true
	} catch {
		// A lost acknowledgement may still have changed the limit. Read it back without a retry.
	}
	if (version !== revision) return
	const updated = await loadStatus()
	if (!updated || status.value !== updated) return
	message.value =
		saved && updated.custom_limit === daily_limit
			? savedNotice
			: '未能确认修改，请核对刷新后的实际日上限。'
}

async function changePace(change: PaceChange) {
	const current = status.value
	if (locked.value || !current?.can_set_limit || !current.interval_seconds) return
	if ('resume' in change) {
		if (
			change.resume !== true ||
			!current.batch_paused ||
			!current.pause_version ||
			change.pause_version !== current.pause_version
		)
			return
	} else if (
		parseInterval(String(change.interval_seconds)) !== change.interval_seconds ||
		change.interval_seconds === current.interval_seconds
	)
		return
	const version = ++revision
	stage.value = 'pace'
	message.value = ''
	batchReviewed.value = false
	const update =
		'resume' in change
			? { resume: true, pause_version: change.pause_version }
			: { interval_seconds: change.interval_seconds }
	let saved = false
	try {
		saved = (await request('amanda_limit', { ...update, confirmed: true })) === true
	} catch {
		// A timeout could have applied the change. Verify the current settings; never replay.
	}
	if (version !== revision) return
	try {
		const result = await request('amanda_status', lookup.value)
		if (version !== revision) return
		const updated = readStatus(result, eligible.value)
		status.value = updated
		const verified =
			'resume' in change
				? updated.batch_paused === false
				: updated.interval_seconds === change.interval_seconds
		message.value =
			saved && verified
				? 'resume' in change
					? resumedNotice
					: intervalNotice
				: '修改未确认，请核对当前发送间隔和暂停状态。'
	} catch {
		if (version !== revision) return
		needsRefresh.value = true
		message.value = '暂时无法确认发送设置，请刷新额度和回执后再操作。'
	} finally {
		if (version === revision) stage.value = 'idle'
	}
}

function keepSubscribers() {
	const p = prepared.value
	if (
		stage.value !== 'idle' ||
		props.disabled ||
		!p ||
		p.enabled ||
		p.channel !== 'directmail' ||
		!p.missing_subscriptions?.length
	)
		return
	const missing = new Set(p.missing_subscriptions)
	const keep = p.recipients.filter((_, index) => !missing.has(index))
	if (!keep.length) return
	edit()
	selected.value = keep
}
function edit() {
	if (stage.value !== 'idle') return
	batchReviewed.value = false
	approved.value = false
	confirming.value = false
	prepared.value = null
}
function reset() {
	waiting.value = 0
	checkingNext.value = false
	retryNumber.value = 0
	checkpoint.value = undefined
	resumeOnly.value = false
	experiment.value = undefined
	experimentPending.value = false
	stopTime.value = ''
	direct.value = false
	tracking.value = false
	timing.value = initialTime()
	savedProfiles.value = {}
	savedMessage.value = ''
	returnToEditor = false
	sample.value = undefined
	editor?.leave()
	editor = undefined
	draftProblem.value = false
	draftNote.value = ''
	restored.value = false
	localLetterTouched = false
	local.value = undefined
	recent.value = undefined
	resumedAddresses.value = []
	draftTimes.value = []
	refreshedAttempts.value = false
	fieldMode.value = false
	overrides.value = {}
	cursor.value = 0
	revision++
	controller?.abort()
	stage.value = 'idle'
	edit()
	needsRefresh.value = false
	attempts.value = []
	selected.value = []
	status.value = null
	return loadStatus(true)
}
async function request(
	action:
		| 'amanda_status'
		| 'amanda_batch_draft'
		| 'amanda_limit'
		| 'amanda_preview'
		| 'amanda_schedule'
		| 'amanda_dispatch',
	payload: object,
	policy?: 'paced-status'
) {
	if (!user.isLogin || !user.login.token) throw new NoAccess()
	const task = new AbortController()
	controller = task
	let timedOut = false
	const timer = window.setTimeout(
		() => {
			timedOut = true
			task.abort()
		},
		action === 'amanda_dispatch' ? 60000 : 20000
	)
	try {
		const data = await requestHealth(action, payload, user.login.token, task.signal, policy)
		task.signal.throwIfAborted()
		return data
	} catch (error) {
		if (timedOut && action === 'amanda_status' && policy === 'paced-status')
			throw new StatusReadUnavailable()
		throw error
	} finally {
		window.clearTimeout(timer)
		if (controller === task) controller = undefined
	}
}
function describe(error: unknown, fallback: string) {
	if (error instanceof NoAccess)
		return error.status === 401
			? '登录已过期。请先保留未保存的内容，再重新登录。'
			: error.status === 403
				? '当前账号暂时无法使用邮箱，请核对登录账号。'
				: '邮件暂时无法打开，请稍后再试。'
	if (error instanceof ReviewRefused && error.message) return error.message
	return fallback
}
async function listDrafts() {
	if (locked.value || activeId.value) return
	const id = ++revision
	stage.value = 'loading'
	message.value = ''
	try {
		const rows = (await request('amanda_batch_draft', { action: 'list' })).recent ?? []
		if (id !== revision) return
		if (!Array.isArray(rows) || rows.length > 20 || !rows.every(isSummary)) throw new Error()
		recent.value = rows
		return rows as BatchSummary[]
	} catch {
		if (id === revision) message.value = '读取名单草稿失败，请重试。'
	} finally {
		if (id === revision) stage.value = 'idle'
	}
}
async function openDraft(summary?: BatchSummary) {
	if (props.reviewId || props.otherCampaign || working.value || props.disabled) return
	if (editor?.dirty) {
		const current = editor
		const version = revision
		if (!(await current.flush()) || version !== revision || current !== editor || current.dirty)
			return
		if (props.reviewId || props.otherCampaign || working.value || props.disabled) return
	}
	reopened.value = summary
	return reset()
}
function createEditor(row: Parameters<typeof batchEditor>[0]) {
	const token = user.login.token
	const current = batchEditor(
		row,
		window,
		async payload => {
			if (!user.isLogin || user.login.token !== token) throw new NoAccess()
			const task = new AbortController()
			const timer = window.setTimeout(() => task.abort(), 20000)
			try {
				const reply = await requestHealth('amanda_batch_draft', payload, token, task.signal)
				task.signal.throwIfAborted()
				return reply
			} finally {
				window.clearTimeout(timer)
			}
		},
		(text, failed = false) => {
			if (editor !== current) return
			draftNote.value = text
			draftProblem.value = failed
		}
	)
	return current
}
async function refresh() {
	if (working.value) return
	if (editor && !draftProblem.value && !(await editor.flush())) return
	if (draftProblem.value && !needsRefresh.value) return
	await loadStatus()
}
async function loadStatus(initial = false, firstStatus?: AmandaStatus) {
	const version = ++revision
	stage.value = 'loading'
	message.value = ''
	countText.value = ''
	selected.value = []
	try {
		if (lookup.value.review_id && !capacity.value) throw new Error('Invalid review ids')
		const value =
			firstStatus && !lookup.value.review_id
				? firstStatus
				: await request('amanda_status', lookup.value)
		if (version !== revision) return
		const ids = lookup.value.review_ids ?? [lookup.value.review_id]
		const restore =
			capacity.value &&
			value.can_set_limit === true &&
			(!editor ||
				needsRefresh.value ||
				checkpoint.value ||
				unresolved.value.size > 0 ||
				(reopened.value && !editor.dirty))
		if (restore) {
			const data = await request('amanda_batch_draft', { action: 'get', review_ids: ids })
			if (version !== revision) return
			const row = readBatch(data, ids, reopened.value ? undefined : props.expectedRecipients)
			if (reopened.value) {
				if (!row.draft) throw new Error()
				resumedAddresses.value = row.eligible
			}
			status.value = readStatus(value, eligible.value)
			draftTimes.value = row.last_sent_at ?? []
			// The server compares attempts to their own receipts. An older
			// acceptance for this address cannot resolve a later lost response.
			unresolved.value = new Set([...(row.attempted ?? []), ...(row.pending ?? [])])
			editor?.leave()
			editor = createEditor(row)
			draftProblem.value = false
			restored.value = !!row.draft
			draftNote.value = row.draft ? '已恢复加密名单草稿' : '逐人修改和收件选择将加密保存至本名单'
			savedProfiles.value = Object.fromEntries(
				(row.profiles ?? []).map(item => [
					item.email.toLowerCase(),
					{ contact: item.contact, company: item.company },
				])
			)
			const d = row.draft
			local.value = d ? { subject: d.subject, body: d.body, design: d.design } : { ...shared.value }
			if (d) {
				overrides.value = Object.fromEntries(
					d.copies
						.filter(c => {
							if (!resumeOnly.value && blocked.value.has(c.recipient)) return false
							// Re-link only copies exactly reproducible from this list.
							// Keep per-person edits and snapshots with missing or changed profiles intact.
							const copy = makeCopy(c.recipient, personFor(c.recipient))
							return c.subject !== copy.subject || c.body !== copy.body
						})
						.map(c => [c.recipient, c])
				)
				fieldMode.value = d.individual
				// Reopening or refreshing repeatedly must never preselect a prior attempt.
				// Prior successes stay selectable for a deliberate repeat outside resume mode.
				updateCheckpoint(d.recipients)
				refreshedAttempts.value = !!checkpoint.value
				selected.value = [...(checkpoint.value?.remaining ?? d.recipients)]
			}
		} else {
			if (reopened.value && !editor) throw new Error()
			status.value = readStatus(value, eligible.value)
		}
		needsRefresh.value = false
		attempts.value = []
		// The owner already picked this list. Preserve their whole choice even
		// when it exceeds today's balance. Never dispatch a silently trimmed subset.
		if (initial && !restored.value && capacity.value && available.value.length <= capacity.value)
			selected.value = [...available.value]
		// During initial load the edit watcher is paused. Persist the new
		// list even if the owner made every edit before submitting it.
		if (initial && restore && !restored.value && selected.value.length) editor?.queue(draftText())
		return status.value
	} catch (error) {
		if (version !== revision) return
		if (!needsRefresh.value) status.value = null
		message.value = describe(error, '暂时无法核对 Amanda 发件设置、额度或回执，请刷新后再审核。')
	} finally {
		if (version === revision) stage.value = 'idle'
	}
}
async function preview() {
	now.value = Date.now() / 1000
	if (!canPreview.value) return
	const version = ++revision
	const snapshot = input.value
	stage.value = 'preview'
	message.value = ''
	approved.value = false
	confirming.value = false
	try {
		if (editor) {
			editor.queue(draftText())
			if (
				!(await editor.flush()) ||
				version !== revision ||
				props.disabled ||
				!ready.value ||
				snapshot !== input.value
			)
				return
		}
		const value = await request('amanda_preview', snapshot)
		if (version !== revision || props.disabled || !ready.value || snapshot !== input.value) return
		prepared.value = readPreview(value, snapshot, eligible.value, status.value!, Date.now() / 1000)
		if (status.value && prepared.value.bounce_24h !== undefined)
			status.value.bounce_24h = prepared.value.bounce_24h
		void nextTick(() => reviewStart.value?.focus({ preventScroll: false }))
	} catch (error) {
		if (version === revision)
			message.value = describe(error, '预览失败，请刷新回执并核对名单、发件信息和邮件内容。')
	} finally {
		if (version === revision) stage.value = 'idle'
	}
}

function validApproval() {
	if (
		stage.value !== 'idle' ||
		props.disabled ||
		!prepared.value ||
		!approved.value ||
		needsRefresh.value ||
		!editor ||
		!status.value?.can_set_limit
	)
		return false
	try {
		readPreview(prepared.value, input.value, eligible.value, status.value!, Date.now() / 1000)
		if (ready.value && !reason.value) return true
	} catch {
		// Only the exact reviewed contents may be sent, and only within this preview window.
	}
	edit()
	message.value = '预览已过期或内容、额度有变，请重新核对。'
	return false
}
function confirm() {
	if (validApproval()) confirming.value = true
}
async function schedule() {
	if (!confirming.value || !prepared.value?.send_at || !timing.value.scheduled || !validApproval())
		return
	const version = ++revision
	const draft = input.value
	const fingerprint = prepared.value.fingerprint
	stage.value = 'scheduling'
	approved.value = false
	confirming.value = false
	message.value = ''
	try {
		const result = await request('amanda_schedule', {
			action: 'create',
			draft,
			fingerprint,
			confirmed: true,
		})
		if (version !== revision) return
		const items = readSchedules(result)
		const item = items.find(row => row.id === result.id)
		if (!item || item.send_at !== draft.send_at || item.total !== draft.recipients.length)
			throw new Error()
		message.value =
			'定时任务 #' +
			item.id +
			' 已保存。修改草稿不会改变已定时的邮件。要调整，请先在「定时发送记录」取消，再重新审核。'
		stage.value = 'idle'
		edit()
		tracking.value = false
		await nextTick()
		if (version === revision) schedules.value?.show(items)
	} catch (error) {
		if (version !== revision) return
		stage.value = 'idle'
		edit()
		message.value = describe(
			error,
			'未能确认是否已定时。请先打开「定时发送记录」核对，勿重复提交。'
		)
	}
}
async function waitForNext(
	receipt: AmandaReceipt,
	version: number,
	deadline: number,
	snapshot: AmandaInput
) {
	const interval = receipt.interval_seconds ?? prepared.value?.interval_seconds
	if (!interval) return ''
	let due = Math.max(Date.now() + interval * 1000, (receipt.next_send_at ?? 0) * 1000)
	const active = () =>
		version === revision &&
		!stopping.value &&
		!props.disabled &&
		ready.value &&
		snapshot === input.value &&
		Date.now() < deadline * 1000
	try {
		// Never mark a recipient or submit mail inside this loop. Every retry
		// reads current holds and quota within the original approval deadline.
		let next: AmandaStatus
		for (let attempt = 0; ; attempt++) {
			while (active()) {
				const left = due - Date.now()
				if (left <= 0) break
				waiting.value = Math.ceil(left / 1000)
				await new Promise(resolve => window.setTimeout(resolve, Math.min(500, left)))
			}
			if (!active()) return ''
			waiting.value = 0
			checkingNext.value = true
			try {
				next = readStatus(await request('amanda_status', { review_id: 0 }, 'paced-status'), [])
				break
			} catch (error) {
				if (!active()) return ''
				if (!(error instanceof StatusReadUnavailable)) throw error
				if (attempt >= retryDelays.length)
					return '已重试 ' + attempt + ' 次，仍无法核实发送设置。已停止本批。'
				retryNumber.value = attempt + 1
				due = Date.now() + retryDelays[attempt] * 1000
			}
		}
		if (!active()) return ''
		// Keep the reviewed draft and its receipts intact during the global guard check.
		if (version === revision && status.value && next.bounce_24h !== undefined)
			status.value.bounce_24h = next.bounce_24h
		if (next.batch_paused) return next.pause_reason || '批量发送已暂停。'
		if (
			!next.enabled ||
			next.block_reason ||
			!next.remaining ||
			(direct.value && !next.directmail_ready)
		)
			return next.block_reason || '邮箱或额度暂不可用，请核对回执。'
		if (
			!next.can_set_limit ||
			!next.interval_seconds ||
			(next.next_send_at ?? 0) * 1000 > Date.now()
		)
			return '发送设置有变化，请刷新后重新审核。'
		return ''
	} catch (error) {
		return describe(error, '暂时无法核实最新发送设置，已停止本批。')
	} finally {
		if (version === revision) {
			waiting.value = 0
			checkingNext.value = false
			retryNumber.value = 0
		}
	}
}
async function send() {
	now.value = Date.now() / 1000
	if (
		initialWait.value ||
		timing.value.scheduled ||
		prepared.value?.send_at ||
		!confirming.value ||
		!validApproval()
	)
		return
	const version = ++revision
	const snapshot = input.value
	const { fingerprint, expires_at } = prepared.value!
	let deadline = expires_at
	stage.value = 'sending'
	stopping.value = false
	confirming.value = false
	approved.value = false
	attempts.value = []
	message.value = ''
	acceptedCount.value = 0
	skippedCount.value = 0
	rejectedCount.value = 0
	let interruption = ''
	for (const [index, recipient] of snapshot.recipients.entries()) {
		if (index > 0) {
			const previous = attempts.value[index - 1].result!
			if (
				!previous.next_send_at &&
				(previous.interval_seconds || prepared.value?.interval_seconds)
			) {
				interruption = '暂时无法核实下一封可发送时间，请重新审核余件。'
				break
			}
			deadline = previous.next_send_at ? previous.next_send_at + resumeGraceSeconds : expires_at
			if (deadline * 1000 <= Date.now()) break
			interruption = await waitForNext(previous, version, deadline, snapshot)
			if (version !== revision) return
			if (interruption) break
		}
		if (version !== revision) return
		if (
			stopping.value ||
			props.disabled ||
			!ready.value ||
			snapshot !== input.value ||
			deadline * 1000 <= Date.now()
		)
			break
		if (!editor || !status.value?.can_set_limit) break
		sendingPosition.value = index + 1
		const marked = await editor.mark(recipient)
		if (version !== revision) return
		if (
			!marked ||
			stopping.value ||
			props.disabled ||
			!ready.value ||
			snapshot !== input.value ||
			deadline * 1000 <= Date.now()
		)
			break
		const row = ref<Attempt>({ recipient, pending: true })
		attempts.value.push(row.value)
		try {
			const receipt = await request('amanda_dispatch', {
				...snapshot,
				fingerprint,
				confirmed: true,
				index,
			})
			if (version !== revision) return
			if (!matchesReceipt(receipt, recipient)) throw new Error()
			row.value.result = receipt
			if (skipInvalid(receipt)) skippedCount.value++
			else if (!snapshot.channel && ordinaryRejection(receipt)) rejectedCount.value++
			else if (receipt.state !== 'accepted') {
				interruption = receiptLabel(receipt) + '。'
				break
			} else {
				acceptedCount.value++
				if (receipt.bounce_reason && (snapshot.channel || !ordinaryBounce(receipt))) {
					interruption = '已收到退信，' + bounceLabel(receipt) + '。'
					break
				}
			}
			// Even a rejected submission must observe the cooldown and status guard.
			if (
				(receipt.state === 'rejected' || receipt.bounce_reason) &&
				!receipt.interval_seconds &&
				!prepared.value?.interval_seconds
			) {
				interruption = '暂时无法核实发送间隔，已停止本批。'
				break
			}
		} catch {
			if (version !== revision) return
			interruption = '未能确认最后一封的结果，请核对回执，勿重复发送。'
			break
		} finally {
			row.value.pending = false
		}
	}
	for (const row of attempts.value) unresolved.value.add(row.recipient)
	updateCheckpoint(snapshot.recipients, snapshot)
	resumeOnly.value = false
	const count = attempts.value.length
	const rest = snapshot.recipients.length - count
	if (rest && !interruption) {
		if (deadline * 1000 <= Date.now())
			interruption = count ? '发送中断超时，请重新审核余件。' : '首次确认已过期，请重新审核。'
		else if (stopping.value) interruption = '已按要求停止发送。'
	}
	message.value =
		interruption +
		(direct.value ? 'DirectMail 已受理 ' : '阿里邮箱已受理 ') +
		acceptedCount.value +
		' 封，' +
		(skippedCount.value ? '已跳过无效地址 ' + skippedCount.value + ' 个，' : '') +
		(rejectedCount.value ? '已拒收 ' + rejectedCount.value + ' 封，' : '') +
		'未提交 ' +
		rest +
		' 封。不会自动重发或续发，请刷新额度和回执。'
	needsRefresh.value = true
	stage.value = 'idle'
	edit()
	selected.value = []
}
</script>

<style scoped>
.resume-panel {
	margin-block: 12px;
	padding: 14px;
	border: 1px solid var(--color-border-1, #d1dfd3);
	border-radius: 8px;
	line-height: 1.6;
	overflow-wrap: anywhere;
}
.resume-panel p {
	margin: 4px 0;
}
.resume-panel button {
	margin-top: 8px;
	max-width: 100%;
	min-height: 40px;
}
.tracking-option {
	margin: 12px 0;
	padding: 12px;
	border-radius: 8px;
	background: var(--color-bg-2, #f6f9fb);
}
.tracking-option small {
	display: block;
	margin-top: 4px;
	line-height: 1.65;
}
.timing {
	margin: 16px 0;
	min-width: 0;
	border: 1px solid var(--color-border-1);
	border-radius: 8px;
	padding: 12px;
}
.timing legend {
	font-weight: 600;
	padding-inline: 6px;
}
.modes {
	display: flex;
	gap: 6px 20px;
	flex-wrap: wrap;
}
.modes label {
	display: flex;
	align-items: center;
	gap: 8px;
	min-height: 42px;
	cursor: pointer;
}
.modes input {
	accent-color: var(--color-primary-1);
}
.schedule-options {
	display: grid;
	grid-template-columns: repeat(auto-fit, minmax(min(100%, 180px), 1fr));
	gap: 10px;
	margin: 12px 0;
	max-width: 740px;
}
.schedule-options label {
	min-width: 0;
}
.schedule-options input,
.schedule-options select {
	display: block;
	width: 100%;
	min-width: 0;
	overflow: clip;
	box-sizing: border-box;
	margin-top: 5px;
	background: transparent;
	color: inherit;
	font-size: 16px;
	line-height: 1.4;
	padding: 7px;
	border: 1px solid var(--color-border-1);
	border-radius: 6px;
	min-height: 42px;
}
.time-lines {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 5px;
	margin-block: 10px;
	padding: 12px;
	border-radius: 6px;
	background: var(--color-bg-2);
	line-height: 1.6;
	overflow-wrap: anywhere;
}
.timing small,
.time-lines small {
	color: var(--color-text-2);
	line-height: 1.6;
}

.recipient-sample {
	max-height: min(58vh, 620px);
	overflow: auto;
}
.preview-sender,
.preview-signature {
	font-size: 13px;
	color: var(--color-text-2);
	overflow-wrap: anywhere;
}
.preview-signature {
	border-top: 1px solid var(--n-border-color, #ddd);
	padding-top: 10px;
}
.template-candidate {
	padding: 8px;
	background: var(--color-bg-2);
	margin: 0;
}
.recipient-sample small {
	color: var(--color-text-2);
}
.review-sample label {
	min-width: 0;
}
.review-sample .choose-copy {
	margin-top: 6px;
}
.recipient-sample,
.layout-review {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 10px;
	margin-block: 14px;
	overflow-wrap: anywhere;
	line-height: 1.6;
}
.layout-actions {
	display: flex;
	align-items: center;
	justify-content: space-between;
	gap: 8px;
	flex-wrap: wrap;
}
.review-links {
	background: var(--color-bg-2, #f6f9fb);
	padding: 12px;
	border-radius: 8px;
}
.layout-review summary {
	cursor: pointer;
}
.merge-summary,
.merge-error {
	margin: 10px 0;
	line-height: 1.6;
}
.merge-error,
.contact-detail {
	color: var(--color-text-2);
}
.sender-details {
	margin-top: 6px;
}
.sender-details summary {
	padding: 6px 0;
	cursor: pointer;
	color: var(--color-primary-hover-1);
}
.compose-start,
.review-start {
	scroll-margin-top: 110px;
}
.personal-copy,
.draft-sample {
	display: grid;
	grid-template-columns: minmax(0, 1fr);
	gap: 10px;
	background: var(--color-bg-2, #f6f9fb);
	border: 1px solid var(--color-border-1);
	border-radius: 8px;
	min-width: 0;
	padding: 14px;
	margin-bottom: 12px;
	overflow-wrap: anywhere;
}
.personal-copy {
	display: flex;
	flex-direction: column;
}
.personal-copy > * {
	min-width: 0;
	max-width: 100%;
}
.choose-copy {
	overflow: clip;
	text-overflow: ellipsis;
	box-sizing: border-box;
	max-width: 100%;
	border: 1px solid var(--color-border-1);
	border-radius: 6px;
	padding: 8px;
	width: 100%;
	min-width: 0;
	color: inherit;
	background: transparent;
}
.personal-copy p:not(.contact-detail) {
	color: #bb2433;
}
.personal-review {
	max-height: 55vh;
	overflow: auto;
	margin-block: 12px;
	border: 1px solid var(--color-border-1);
	border-radius: 8px;
}
.personal-review article {
	padding: 14px;
	overflow-wrap: anywhere;
}
.personal-review article + article {
	border-top: 1px solid var(--color-border-1);
}
.personal-review h4 {
	margin: 10px 0;
}
/* The modal compensates for the hidden desktop scrollbar with a right margin.
   Let that margin fit within the page instead of adding it to 100% in WebKit. */
:global(html:has(.amanda):has(.schedules)) {
	width: auto;
}
.amanda {
	overflow-wrap: anywhere;
}
dl {
	display: grid;
	grid-template-columns: max-content minmax(0, 1fr);
	gap: 4px 14px;
}
dt {
	color: var(--n-text-color-3, inherit);
}
dd {
	margin: 0;
}
@media (max-width: 480px) {
	dl {
		grid-template-columns: minmax(0, 1fr);
	}
	dt {
		font-size: 13px;
	}
	.personal-copy {
		padding: 10px;
	}
	.choose-copy,
	.personal-copy :deep(input),
	.personal-copy :deep(textarea) {
		font-size: 16px;
		min-width: 0;
	}
	.addresses :deep(.n-checkbox) {
		min-height: 30px;
		max-width: 100%;
	}
	dd {
		margin-bottom: 6px;
	}
}
.addresses {
	display: flex;
	flex-direction: column;
	align-items: flex-start;
	gap: 6px;
	max-height: 240px;
	overflow: auto;
}
.addresses :deep(.n-checkbox) {
	flex: none;
	max-width: 100%;
}
.retry-options {
	margin-top: 12px;
	padding: 10px 12px;
	border: 1px solid var(--color-border-1);
	border-radius: 6px;
	line-height: 1.6;
}
.retry-options p:first-child {
	margin-bottom: 8px;
}
.retry-options p:last-child {
	margin-top: 8px;
	color: var(--color-text-2);
}
pre {
	font: inherit;
	white-space: pre-wrap;
}
.sent-mark,
.repeat-note {
	font-size: 13px;
	font-weight: 600;
	color: var(--color-text-1);
	background: rgba(232, 158, 25, 0.16);
	border-radius: 5px;
}
.sent-mark {
	display: inline-block;
	box-sizing: border-box;
	max-width: 100%;
	margin-block: 2px;
	padding: 2px 6px;
}
.repeat-note {
	padding: 8px 10px;
	margin-top: 8px;
}
.signature {
	padding-top: 12px;
	border-top: 1px solid var(--n-border-color);
}
</style>
