<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ArrowLeft, BellRing, CalendarClock, Clock3, Pause, Play, Plus, Trash2 } from '@lucide/vue'
import { apiClient } from '../api/client'
import { useAuthStore } from '../stores/auth'
import { useFamilyStore } from '../stores/family'
import { useMedicineStore } from '../stores/medicine'
import type { FamilyMember, Medicine } from '../api/types'

interface Regimen {
  id:string; medicine_id:string; medicine_name:string; patient_user_id:string; patient_username:string
  created_by_user_id:string; starts_on:string; ends_on?:string|null; dose_amount:number; dose_unit:string
  schedule:{times:string[];weekdays?:number[]}; notes?:string; delivery_scope:'patient'|'household'
  timezone:string; active:boolean
}
interface Intake {
  id:string; medicine_name:string; patient_user_id:string; patient_username:string; due_at:string
  status:'pending'|'taken'|'not_taken'; amount:number; unit:string
  confirmed_by_username?:string; confirmed_at?:string; notes?:string
}
const {t,locale}=useI18n()
const router=useRouter()
const auth=useAuthStore()
const family=useFamilyStore()
const medicineStore=useMedicineStore()
const regimens=ref<Regimen[]>([])
const intakes=ref<Intake[]>([])
const loading=ref(false)
const saving=ref(false)
const pageError=ref('')
const feedback=ref('')
const timeText=ref('08:00')
const selectedWeekdays=ref<number[]>([1,2,3,4,5,6,7])
const form=reactive({
  medicine_id:'',patient_user_id:'',starts_on:new Date().toISOString().slice(0,10),ends_on:'',
  dose_amount:1,delivery_scope:'patient' as 'patient'|'household',notes:'',
  timezone:Intl.DateTimeFormat().resolvedOptions().timeZone||'UTC'
})
const canManage = computed(() => auth.user?.role === 'admin' || auth.user?.role === 'operator')
const members=computed(()=>family.members.filter((m:FamilyMember)=>m.enabled&&!m.is_guest))
const selectedMedicine=computed(()=>medicineStore.medicines.find((m:Medicine)=>m.id===form.medicine_id))
const weekdays=[1,2,3,4,5,6,7]
function formatDate(value:string){
  const d=new Date(value);return Number.isNaN(d.getTime())?value:new Intl.DateTimeFormat(locale.value,{dateStyle:'medium'}).format(d)
}
function formatDateTime(value:string){
  const d=new Date(value);return Number.isNaN(d.getTime())?value:new Intl.DateTimeFormat(locale.value,{dateStyle:'medium',timeStyle:'short'}).format(d)
}
function toggleWeekday(day:number){
  selectedWeekdays.value=selectedWeekdays.value.includes(day)
    ? selectedWeekdays.value.filter(v=>v!==day)
    : [...selectedWeekdays.value,day].sort((a,b)=>a-b)
}
async function loadRegimens(){regimens.value=await apiClient.get<Regimen[]>('/api/v1/medicines/regimens')||[]}
async function loadIntakes(){intakes.value=await apiClient.get<Intake[]>('/api/v1/medicines/intakes',{limit:200})||[]}
async function loadData(){
  loading.value=true;pageError.value=''
  try{
    const requests: Promise<unknown>[] = [loadRegimens(),loadIntakes()]
    if(canManage.value)requests.push(medicineStore.fetchMedicines(),family.fetchMembers())
    await Promise.all(requests)
    if(canManage.value){
      if(!form.patient_user_id)form.patient_user_id=members.value.find(m=>m.id===auth.user?.id)?.id||members.value[0]?.id||''
      if(!form.medicine_id&&medicineStore.medicines.length)form.medicine_id=medicineStore.medicines[0].id
    }
  }catch{pageError.value=t('medicineRegimens.loadFailed')}
  finally{loading.value=false}
}
async function createRegimen(){
  pageError.value='';feedback.value=''
  const times=timeText.value.split(',').map(v=>v.trim()).filter(Boolean)
  if(!form.medicine_id||!form.patient_user_id||!times.length||!selectedWeekdays.value.length){
    pageError.value=t('medicineRegimens.requiredFields');return
  }
  if(times.some(v=>!/^([01]\d|2[0-3]):[0-5]\d$/.test(v))){
    pageError.value=t('medicineRegimens.invalidTimes');return
  }
  if(form.dose_amount<=0){pageError.value=t('medicineRegimens.invalidDose');return}
  saving.value=true
  try{
    const schedule={times:[...new Set(times)],weekdays:selectedWeekdays.value.length===7?[]:[...selectedWeekdays.value]}
    await apiClient.post('/api/v1/medicines/regimens',{
      ...form,ends_on:form.ends_on||'',dose_unit:selectedMedicine.value?.unit||'compresse',schedule
    })
    feedback.value=t('medicineRegimens.created')
    form.ends_on='';form.dose_amount=1;form.notes='';timeText.value='08:00';selectedWeekdays.value=[1,2,3,4,5,6,7]
    await Promise.all([loadRegimens(),loadIntakes()])
  }catch{pageError.value=t('medicineRegimens.saveFailed')}
  finally{saving.value=false}
}
async function setActive(item:Regimen,active:boolean){
  pageError.value=''
  try{await apiClient.put('/api/v1/medicines/regimens/'+encodeURIComponent(item.id)+'/active',{active});await loadRegimens()}
  catch{pageError.value=t('medicineRegimens.updateFailed')}
}
async function deleteRegimen(item:Regimen){
  if(!window.confirm(t('medicineRegimens.confirmDelete',{name:item.medicine_name})))return
  try{await apiClient.delete('/api/v1/medicines/regimens/'+encodeURIComponent(item.id));await Promise.all([loadRegimens(),loadIntakes()])}
  catch{pageError.value=t('medicineRegimens.deleteFailed')}
}
function statusLabel(status:Intake['status']){return t('medicineRegimens.status.'+status)}
onMounted(loadData)
</script>
<template>
 <div class="medicine-regimens-view">
  <header class="glass-panel regimen-header">
   <div>
    <button class="btn-back" type="button" @click="router.push('/medicines')"><ArrowLeft :size="16"/>{{t('medicineRegimens.backToMedicines')}}</button>
    <h1 class="page-title">{{t('medicineRegimens.title')}}</h1><p class="page-subtitle">{{t('medicineRegimens.subtitle')}}</p>
   </div>
   <div class="regimen-header-icon"><CalendarClock :size="28"/></div>
  </header>
  <p v-if="pageError" class="regimen-feedback is-error" role="alert">{{pageError}}</p>
  <p v-if="feedback" class="regimen-feedback is-success" role="status">{{feedback}}</p>
  <section v-if="canManage" class="glass-panel regimen-section">
   <div class="section-title-row"><div><h2>{{t('medicineRegimens.createTitle')}}</h2><p>{{t('medicineRegimens.createSubtitle')}}</p></div><Plus :size="20"/></div>
   <form class="regimen-form" @submit.prevent="createRegimen">
    <div class="regimen-form-grid">
     <label><span>{{t('medicineRegimens.medicine')}}</span>
      <select v-model="form.medicine_id" class="form-input" required>
       <option value="" disabled>{{t('medicineRegimens.chooseMedicine')}}</option>
       <option v-for="medicine in medicineStore.medicines" :key="medicine.id" :value="medicine.id">{{medicine.name}} · {{medicine.quantity}} {{medicine.unit}}</option>
      </select>
     </label>
     <label><span>{{t('medicineRegimens.patient')}}</span>
      <select v-model="form.patient_user_id" class="form-input" required>
       <option value="" disabled>{{t('medicineRegimens.choosePatient')}}</option>
       <option v-for="member in members" :key="member.id" :value="member.id">{{member.username}}</option>
      </select>
     </label>
     <label><span>{{t('medicineRegimens.startsOn')}}</span><input v-model="form.starts_on" class="form-input" type="date" required/></label>
     <label><span>{{t('medicineRegimens.endsOn')}}</span><input v-model="form.ends_on" class="form-input" type="date" :min="form.starts_on"/></label>
     <label><span>{{t('medicineRegimens.dose')}} ({{selectedMedicine?.unit||'—'}})</span><input v-model.number="form.dose_amount" class="form-input" type="number" min="0.001" step="any" required/></label>
     <label><span>{{t('medicineRegimens.times')}}</span><input v-model="timeText" class="form-input" type="text" placeholder="08:00, 14:00, 20:00" required/><small>{{t('medicineRegimens.timesHelp')}}</small></label>
    </div>
    <div class="regimen-days">
     <span class="regimen-label">{{t('medicineRegimens.weekdays')}}</span>
     <div class="weekday-options">
      <label v-for="day in weekdays" :key="day"><input type="checkbox" :checked="selectedWeekdays.includes(day)" @change="toggleWeekday(day)"/><span>{{t('medicineRegimens.days.'+day)}}</span></label>
     </div>
    </div>
    <div class="regimen-scope">
     <label><span>{{t('medicineRegimens.notificationScope')}}</span>
      <select v-model="form.delivery_scope" class="form-input">
       <option value="patient">{{t('medicineRegimens.patientOnly')}}</option>
       <option value="household">{{t('medicineRegimens.household')}}</option>
      </select>
     </label>
     <p>{{form.delivery_scope==='household'?t('medicineRegimens.householdHelp'):t('medicineRegimens.patientHelp')}}</p>
    </div>
    <label class="regimen-notes"><span>{{t('medicineRegimens.instructions')}}</span><textarea v-model="form.notes" class="form-input" rows="2" maxlength="4000" :placeholder="t('medicineRegimens.instructionsPlaceholder')"></textarea></label>
    <div class="regimen-form-footer"><span class="timezone-hint">{{t('medicineRegimens.timezone')}}: {{form.timezone}}</span>
     <button class="btn-primary-add" type="submit" :disabled="saving||!medicineStore.medicines.length||!members.length"><Plus :size="16"/>{{saving?t('medicineRegimens.saving'):t('medicineRegimens.create')}}</button>
    </div>
   </form>
  </section>
  <section class="glass-panel regimen-section">
   <div class="section-title-row"><div><h2>{{t('medicineRegimens.activeTitle')}}</h2><p>{{t('medicineRegimens.activeSubtitle')}}</p></div><BellRing :size="20"/></div>
   <div v-if="loading" class="regimen-empty">{{t('common.loading')}}</div>
   <div v-else-if="!regimens.length" class="regimen-empty">{{t('medicineRegimens.noRegimens')}}</div>
   <div v-else class="regimen-list">
    <article v-for="item in regimens" :key="item.id" class="regimen-card">
     <div class="regimen-card-main">
      <div class="regimen-card-title"><strong>{{item.medicine_name}}</strong><span class="regimen-state" :class="{'is-paused':!item.active}">{{item.active?t('medicineRegimens.active'):t('medicineRegimens.paused')}}</span></div>
      <p>{{t('medicineRegimens.forPatient',{name:item.patient_username})}}</p>
      <p>{{item.dose_amount}} {{item.dose_unit}} · {{item.schedule.times.join(', ')}}</p>
      <p>{{formatDate(item.starts_on)}} — {{item.ends_on?formatDate(item.ends_on):t('medicineRegimens.noEndDate')}}</p>
      <p>{{item.delivery_scope==='household'?t('medicineRegimens.household'):t('medicineRegimens.patientOnly')}}</p>
      <p v-if="item.notes" class="regimen-notes-preview">{{item.notes}}</p>
     </div>
     <div class="regimen-card-actions" v-if="item.created_by_user_id===auth.user?.id||auth.user?.role==='admin'">
      <button type="button" class="btn-icon" :aria-label="item.active?t('medicineRegimens.pause'):t('medicineRegimens.resume')" @click="setActive(item,!item.active)"><Pause v-if="item.active" :size="17"/><Play v-else :size="17"/></button>
      <button type="button" class="btn-icon text-danger" :aria-label="t('medicineRegimens.delete')" @click="deleteRegimen(item)"><Trash2 :size="17"/></button>
     </div>
    </article>
   </div>
  </section>
  <section class="glass-panel regimen-section">
   <div class="section-title-row"><div><h2>{{t('medicineRegimens.historyTitle')}}</h2><p>{{t('medicineRegimens.historySubtitle')}}</p></div><Clock3 :size="20"/></div>
   <div v-if="!intakes.length" class="regimen-empty">{{t('medicineRegimens.noHistory')}}</div>
   <div v-else class="intake-history-list">
    <article v-for="item in intakes" :key="item.id" class="intake-history-row">
     <div class="intake-history-copy">
      <strong>{{item.medicine_name}}</strong><span>{{item.patient_username}} · {{formatDateTime(item.due_at)}}</span>
      <small>{{item.amount}} {{item.unit}} · {{statusLabel(item.status)}}</small>
      <small v-if="item.confirmed_by_username">{{t('medicineRegimens.confirmedBy',{name:item.confirmed_by_username})}}</small>
      <small v-if="item.notes">{{item.notes}}</small>
     </div>
     <router-link class="btn-open-intake" :to="'/medicines/intake/'+item.id">{{t('medicineRegimens.open')}}</router-link>
    </article>
   </div>
  </section>
 </div>
</template>
<style scoped>
.medicine-regimens-view{display:flex;flex-direction:column;gap:1rem;padding-bottom:2rem}
.regimen-header{padding:1.2rem;display:flex;align-items:center;justify-content:space-between;gap:1rem}
.regimen-header-icon{width:52px;height:52px;display:flex;align-items:center;justify-content:center;border-radius:14px;color:var(--primary);background:var(--primary-light,rgba(14,165,233,.12))}
.btn-back{display:inline-flex;align-items:center;gap:.4rem;border:0;background:transparent;color:var(--text-muted);padding:0 0 .6rem;cursor:pointer}
.regimen-section{padding:1.2rem;display:flex;flex-direction:column;gap:1rem}
.section-title-row{display:flex;align-items:center;justify-content:space-between;gap:1rem;color:var(--primary)}
.section-title-row h2{color:var(--text-main);margin:0;font-size:1.05rem}
.section-title-row p{margin:.25rem 0 0;color:var(--text-muted);font-size:.82rem}
.regimen-form{display:flex;flex-direction:column;gap:1rem}
.regimen-form-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:.9rem}
.regimen-form-grid label,.regimen-scope label,.regimen-notes{display:flex;flex-direction:column;gap:.4rem;min-width:0;color:var(--text-main);font-size:.85rem;font-weight:600}
.regimen-form-grid small{color:var(--text-muted);font-weight:400}
.regimen-label{display:block;font-size:.85rem;font-weight:600;color:var(--text-main);margin-bottom:.5rem}
.weekday-options{display:flex;gap:.45rem;flex-wrap:wrap}
.weekday-options label{display:flex;align-items:center;gap:.35rem;padding:.45rem .6rem;border:1px solid var(--border-color);border-radius:.6rem;font-size:.8rem}
.regimen-scope{display:grid;grid-template-columns:minmax(180px,1fr) 2fr;align-items:end;gap:1rem}
.regimen-scope p{margin:0 0 .35rem;color:var(--text-muted);font-size:.82rem}
.regimen-form-footer{display:flex;align-items:center;justify-content:space-between;gap:1rem;flex-wrap:wrap}
.timezone-hint{color:var(--text-muted);font-size:.75rem}
.regimen-list{display:flex;flex-direction:column;gap:.75rem}
.regimen-card{display:flex;justify-content:space-between;gap:1rem;padding:1rem;border:1px solid var(--border-color);border-radius:.8rem;background:var(--bg-card)}
.regimen-card-main{min-width:0}
.regimen-card-main p{margin:.25rem 0;color:var(--text-muted);font-size:.82rem;overflow-wrap:anywhere}
.regimen-card-title{display:flex;align-items:center;gap:.65rem;flex-wrap:wrap;color:var(--text-main)}
.regimen-state{font-size:.68rem;padding:.15rem .45rem;border-radius:1rem;background:rgba(16,185,129,.12);color:#059669}
.regimen-state.is-paused{background:rgba(148,163,184,.16);color:var(--text-muted)}
.regimen-card-actions{display:flex;align-items:flex-start;gap:.35rem}
.regimen-notes-preview{white-space:pre-wrap}
.regimen-empty{text-align:center;color:var(--text-muted);padding:1.5rem}
.intake-history-list{display:flex;flex-direction:column;gap:.6rem}
.intake-history-row{display:flex;align-items:center;justify-content:space-between;gap:1rem;padding:.85rem;border:1px solid var(--border-color);border-radius:.7rem}
.intake-history-copy{display:flex;flex-direction:column;gap:.2rem;min-width:0;color:var(--text-main)}
.intake-history-copy span,.intake-history-copy small{color:var(--text-muted);font-size:.78rem;overflow-wrap:anywhere}
.btn-open-intake{color:var(--primary);font-size:.8rem;text-decoration:none;white-space:nowrap}
.regimen-feedback{padding:.75rem 1rem;border-radius:.65rem;background:var(--bg-card)}
.regimen-feedback.is-error{color:var(--color-danger)}
.regimen-feedback.is-success{color:var(--color-success,#059669)}
@media(max-width:640px){.regimen-form-grid{grid-template-columns:1fr}.regimen-scope{grid-template-columns:1fr}.regimen-card,.intake-history-row{align-items:flex-start}.regimen-header{align-items:flex-start}}
</style>
