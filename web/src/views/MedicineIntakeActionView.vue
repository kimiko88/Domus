<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ArrowLeft, CheckCircle2, Pill, XCircle } from '@lucide/vue'
import { apiClient } from '../api/client'
import { useAuthStore } from '../stores/auth'
interface Intake {
 id:string;medicine_name:string;patient_user_id:string;patient_username:string;due_at:string
 status:'pending'|'taken'|'not_taken';amount:number;unit:string;confirmed_by_username?:string
 confirmed_at?:string;notes?:string
}
const route=useRoute(),router=useRouter(),{t,locale}=useI18n(),auth=useAuthStore()
const intake=ref<Intake|null>(null),loading=ref(true),submitting=ref(false),notes=ref('')
const errorMessage=ref(''),successMessage=ref('')
const canConfirm=computed(()=>Boolean(intake.value&&intake.value.status==='pending'&&auth.user?.id===intake.value.patient_user_id))
function formatDateTime(value:string){
 const d=new Date(value);return Number.isNaN(d.getTime())?value:new Intl.DateTimeFormat(locale.value,{dateStyle:'full',timeStyle:'short'}).format(d)
}
async function loadIntake(){
 loading.value=true;errorMessage.value=''
 try{intake.value=await apiClient.get<Intake>('/api/v1/medicines/intakes/'+encodeURIComponent(String(route.params.id)));notes.value=intake.value.notes||''}
 catch{errorMessage.value=t('medicineRegimens.loadFailed')}
 finally{loading.value=false}
}
async function confirm(status:'taken'|'not_taken'){
 if(!canConfirm.value||submitting.value)return
 submitting.value=true;errorMessage.value='';successMessage.value=''
 try{
  intake.value=await apiClient.post<Intake>('/api/v1/medicines/intakes/'+encodeURIComponent(String(route.params.id))+'/confirm',{status,notes:notes.value.trim()})
  successMessage.value=t(status==='taken'?'medicineRegimens.confirmedTaken':'medicineRegimens.confirmedNotTaken')
 }catch(error:any){
  if(error?.status===409){await loadIntake();errorMessage.value=t('medicineRegimens.alreadyResolved')}
  else if(error?.status===403)errorMessage.value=t('medicineRegimens.onlyPatient')
  else errorMessage.value=t('medicineRegimens.confirmFailed')
 }finally{submitting.value=false}
}
onMounted(async()=>{
 await loadIntake()
 const action=typeof route.query.intake_action==='string'?route.query.intake_action:''
 if(action==='taken'&&canConfirm.value)await confirm('taken')
 else if(action==='not_taken'&&canConfirm.value)await confirm('not_taken')
})
</script>
<template>
 <div class="medicine-intake-view">
  <header class="glass-panel intake-header">
   <button class="btn-back" type="button" @click="router.push('/medicines/regimens')"><ArrowLeft :size="16"/>{{t('medicineRegimens.backToRegimens')}}</button>
   <h1 class="page-title">{{t('medicineRegimens.intakeTitle')}}</h1><p class="page-subtitle">{{t('medicineRegimens.intakeSubtitle')}}</p>
  </header>
  <section v-if="loading" class="glass-panel intake-panel">{{t('common.loading')}}</section>
  <section v-else-if="intake" class="glass-panel intake-panel">
   <div class="intake-medicine"><span class="intake-pill-icon"><Pill :size="24"/></span><div><h2>{{intake.medicine_name}}</h2><p>{{intake.amount}} {{intake.unit}}</p></div></div>
   <dl class="intake-details">
    <div><dt>{{t('medicineRegimens.patient')}}</dt><dd>{{intake.patient_username}}</dd></div>
    <div><dt>{{t('medicineRegimens.scheduledAt')}}</dt><dd>{{formatDateTime(intake.due_at)}}</dd></div>
    <div><dt>{{t('medicineRegimens.statusLabel')}}</dt><dd>{{t('medicineRegimens.status.'+intake.status)}}</dd></div>
    <div v-if="intake.confirmed_by_username"><dt>{{t('medicineRegimens.confirmedByLabel')}}</dt><dd>{{intake.confirmed_by_username}}</dd></div>
    <div v-if="intake.confirmed_at"><dt>{{t('medicineRegimens.confirmedAt')}}</dt><dd>{{formatDateTime(intake.confirmed_at)}}</dd></div>
   </dl>
   <p v-if="errorMessage" class="intake-message is-error" role="alert">{{errorMessage}}</p>
   <p v-if="successMessage" class="intake-message is-success" role="status">{{successMessage}}</p>
   <template v-if="canConfirm">
    <label class="intake-notes"><span>{{t('medicineRegimens.notesLabel')}}</span><textarea v-model="notes" class="form-input" rows="3" maxlength="4000" :placeholder="t('medicineRegimens.notesPlaceholder')"></textarea></label>
    <div class="intake-actions">
     <button type="button" class="btn-taken" :disabled="submitting" @click="confirm('taken')"><CheckCircle2 :size="18"/>{{t('medicineRegimens.actionTaken')}}</button>
     <button type="button" class="btn-not-taken" :disabled="submitting" @click="confirm('not_taken')"><XCircle :size="18"/>{{t('medicineRegimens.actionNotTaken')}}</button>
    </div>
   </template>
   <p v-else-if="intake.status==='pending'" class="intake-message">{{t('medicineRegimens.onlyPatient')}}</p>
   <p v-if="intake.notes" class="intake-saved-notes">{{t('medicineRegimens.savedNotes')}}: {{intake.notes}}</p>
   <button class="btn-back-to-cabinet" type="button" @click="router.push('/medicines')">{{t('medicineRegimens.backToCabinet')}}</button>
  </section>
  <p v-else class="glass-panel intake-panel">{{errorMessage}}</p>
 </div>
</template>
<style scoped>
.medicine-intake-view{display:flex;flex-direction:column;gap:1rem;max-width:760px;margin:0 auto;padding-bottom:2rem}
.intake-header,.intake-panel{padding:1.25rem}
.btn-back{display:inline-flex;align-items:center;gap:.4rem;border:0;background:transparent;color:var(--text-muted);padding:0 0 .6rem;cursor:pointer}
.intake-medicine{display:flex;align-items:center;gap:.9rem;padding-bottom:1rem;border-bottom:1px solid var(--border-color)}
.intake-pill-icon{width:48px;height:48px;display:flex;align-items:center;justify-content:center;border-radius:13px;color:var(--primary);background:var(--primary-light,rgba(14,165,233,.12))}
.intake-medicine h2{color:var(--text-main);margin:0;font-size:1.15rem}.intake-medicine p{margin:.25rem 0 0;color:var(--text-muted)}
.intake-details{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:.8rem;padding:1rem 0;margin:0}
.intake-details div{min-width:0}.intake-details dt{font-size:.75rem;color:var(--text-muted)}.intake-details dd{margin:.2rem 0 0;color:var(--text-main);font-weight:600;overflow-wrap:anywhere}
.intake-notes{display:flex;flex-direction:column;gap:.4rem;color:var(--text-main);font-size:.85rem}
.intake-actions{display:grid;grid-template-columns:1fr 1fr;gap:.7rem;margin-top:1rem}
.btn-taken,.btn-not-taken{min-height:48px;display:flex;align-items:center;justify-content:center;gap:.5rem;border:0;border-radius:.7rem;padding:.75rem;color:#fff;font-weight:700;cursor:pointer}
.btn-taken{background:#059669}.btn-not-taken{background:#be123c}.btn-taken:disabled,.btn-not-taken:disabled{opacity:.6;cursor:wait}
.intake-message{margin:.8rem 0;padding:.75rem;border-radius:.6rem;background:var(--bg-card);color:var(--text-muted)}
.intake-message.is-error{color:var(--color-danger)}.intake-message.is-success{color:#059669}
.intake-saved-notes{white-space:pre-wrap;color:var(--text-muted);font-size:.85rem}
.btn-back-to-cabinet{margin-top:1rem;border:1px solid var(--border-color);background:transparent;color:var(--text-main);padding:.65rem .9rem;border-radius:.6rem}
@media(max-width:560px){.intake-details{grid-template-columns:1fr}.intake-actions{grid-template-columns:1fr}}
</style>
