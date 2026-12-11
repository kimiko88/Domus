package handlers

import(
 "encoding/json"
 "errors"
 "net/http"
 appmedicine "github.com/domus-hub/domus/internal/application/medicine"
 domainmedicine "github.com/domus-hub/domus/internal/domain/medicine"
 domainuser "github.com/domus-hub/domus/internal/domain/user"
 domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
 "github.com/go-chi/chi/v5"
)
func canViewMedicineRegimen(current *domainuser.User, item *domainmedicine.Regimen) bool {
	if current == nil || item == nil || current.Role == domainuser.RoleGuest || current.IsGuest {
		return false
	}
	return current.Role == domainuser.RoleAdmin ||
		current.ID == item.CreatedByUserID ||
		current.ID == item.PatientUserID ||
		item.DeliveryScope == domainmedicine.DeliveryScopeHousehold
}

func canViewMedicineIntake(current *domainuser.User, item *domainmedicine.Intake) bool {
	if current == nil || item == nil || current.Role == domainuser.RoleGuest || current.IsGuest {
		return false
	}
	return current.Role == domainuser.RoleAdmin ||
		current.ID == item.PatientUserID ||
		item.DeliveryScope == domainmedicine.DeliveryScopeHousehold
}

type MedicineRegimenHandler struct{service *appmedicine.RegimenService}
func NewMedicineRegimenHandler(service *appmedicine.RegimenService)*MedicineRegimenHandler{return &MedicineRegimenHandler{service:service}}
func(h *MedicineRegimenHandler)RegisterRoutes(r chi.Router){
 r.Get("/medicines/regimens",h.ListRegimens);r.Post("/medicines/regimens",h.CreateRegimen);r.Get("/medicines/intakes",h.ListIntakes)
 r.Get("/medicines/intakes/{intake_id}",h.GetIntake);r.Post("/medicines/intakes/{intake_id}/confirm",h.ConfirmIntake)
 r.Put("/medicines/regimens/{regimen_id}/active",h.SetRegimenActive);r.Delete("/medicines/regimens/{regimen_id}",h.DeleteRegimen)
}
func(h *MedicineRegimenHandler)ListRegimens(w http.ResponseWriter,r *http.Request){
 current:=domusmw.GetUser(r.Context())
 if current==nil{writeError(w,http.StatusUnauthorized,"UNAUTHENTICATED","authentication required");return}
 if current.Role==domainuser.RoleGuest||current.IsGuest{writeError(w,http.StatusForbidden,"FORBIDDEN","guest accounts cannot access medicine regimens");return}
 items,err:=h.service.ListRegimens(r.Context())
 if err!=nil{writeError(w,http.StatusInternalServerError,"REGIMEN_LIST_FAILED","could not load medicine regimens");return}
 visible:=make([]*domainmedicine.Regimen,0,len(items))
 for _,item:=range items{if canViewMedicineRegimen(current,item){visible=append(visible,item)}}
 writeJSON(w,http.StatusOK,visible)
}
func(h *MedicineRegimenHandler)CreateRegimen(w http.ResponseWriter,r *http.Request){
 current:=domusmw.GetUser(r.Context());if current==nil{writeError(w,http.StatusUnauthorized,"UNAUTHENTICATED","authentication required");return}
 var req appmedicine.CreateRegimenRequest;if err:=json.NewDecoder(r.Body).Decode(&req);err!=nil{writeError(w,http.StatusBadRequest,"INVALID_JSON","malformed regimen payload");return}
 item,err:=h.service.CreateRegimen(r.Context(),current.ID,req);if err!=nil{
  if errors.Is(err,domainmedicine.ErrRegimenForbidden){writeError(w,http.StatusForbidden,"REGIMEN_FORBIDDEN","only an administrator or operator can create a medicine regimen");return}
  if errors.Is(err,domainmedicine.ErrInvalidRegimen){writeError(w,http.StatusBadRequest,"INVALID_REGIMEN","check the medicine, patient, dates, dose, timezone and schedule");return}
  if errors.Is(err,domainmedicine.ErrMedicineNotFound){writeError(w,http.StatusNotFound,"MEDICINE_NOT_FOUND","medicine not found");return}
  writeError(w,http.StatusInternalServerError,"REGIMEN_CREATE_FAILED","could not create medicine regimen");return
 };writeJSON(w,http.StatusCreated,item)
}
func(h *MedicineRegimenHandler)SetRegimenActive(w http.ResponseWriter,r *http.Request){
 current:=domusmw.GetUser(r.Context());if current==nil{writeError(w,http.StatusUnauthorized,"UNAUTHENTICATED","authentication required");return}
 id:=chi.URLParam(r,"regimen_id");existing,err:=h.service.GetRegimen(r.Context(),id);if err!=nil{writeError(w,http.StatusNotFound,"REGIMEN_NOT_FOUND","medicine regimen not found");return}
 if existing.CreatedByUserID!=current.ID&&current.Role!=domainuser.RoleAdmin{writeError(w,http.StatusForbidden,"FORBIDDEN","only the creator or an administrator can edit this regimen");return}
 var req struct{Active bool `json:"active"`};if err:=json.NewDecoder(r.Body).Decode(&req);err!=nil{writeError(w,http.StatusBadRequest,"INVALID_JSON","malformed active-state payload");return}
 if err:=h.service.SetRegimenActive(r.Context(),id,req.Active);err!=nil{writeError(w,http.StatusInternalServerError,"REGIMEN_UPDATE_FAILED","could not update medicine regimen");return}
 updated,err:=h.service.GetRegimen(r.Context(),id);if err!=nil{writeError(w,http.StatusInternalServerError,"REGIMEN_READ_FAILED","could not reload medicine regimen");return};writeJSON(w,http.StatusOK,updated)
}
func(h *MedicineRegimenHandler)DeleteRegimen(w http.ResponseWriter,r *http.Request){
 current:=domusmw.GetUser(r.Context());if current==nil{writeError(w,http.StatusUnauthorized,"UNAUTHENTICATED","authentication required");return}
 id:=chi.URLParam(r,"regimen_id");existing,err:=h.service.GetRegimen(r.Context(),id);if err!=nil{writeError(w,http.StatusNotFound,"REGIMEN_NOT_FOUND","medicine regimen not found");return}
 if existing.CreatedByUserID!=current.ID&&current.Role!=domainuser.RoleAdmin{writeError(w,http.StatusForbidden,"FORBIDDEN","only the creator or an administrator can delete this regimen");return}
 if err:=h.service.DeleteRegimen(r.Context(),id);err!=nil{writeError(w,http.StatusInternalServerError,"REGIMEN_DELETE_FAILED","could not delete medicine regimen");return};writeJSON(w,http.StatusOK,map[string]string{"deleted":id})
}
func(h *MedicineRegimenHandler)ListIntakes(w http.ResponseWriter,r *http.Request){
 current:=domusmw.GetUser(r.Context())
 if current==nil{writeError(w,http.StatusUnauthorized,"UNAUTHENTICATED","authentication required");return}
 if current.Role==domainuser.RoleGuest||current.IsGuest{writeError(w,http.StatusForbidden,"FORBIDDEN","guest accounts cannot access medicine intake history");return}
 items,err:=h.service.ListIntakes(r.Context(),200)
 if err!=nil{writeError(w,http.StatusInternalServerError,"INTAKE_LIST_FAILED","could not load medicine intake history");return}
 visible:=make([]*domainmedicine.Intake,0,len(items))
 for _,item:=range items{if canViewMedicineIntake(current,item){visible=append(visible,item)}}
 writeJSON(w,http.StatusOK,visible)
}
func(h *MedicineRegimenHandler)GetIntake(w http.ResponseWriter,r *http.Request){
 current:=domusmw.GetUser(r.Context())
 if current==nil{writeError(w,http.StatusUnauthorized,"UNAUTHENTICATED","authentication required");return}
 item,err:=h.service.GetIntake(r.Context(),chi.URLParam(r,"intake_id"))
 if err!=nil{
  if errors.Is(err,domainmedicine.ErrIntakeNotFound){writeError(w,http.StatusNotFound,"INTAKE_NOT_FOUND","medicine intake not found");return}
  writeError(w,http.StatusInternalServerError,"INTAKE_READ_FAILED","could not load medicine intake");return
 }
 if !canViewMedicineIntake(current,item){
  writeError(w,http.StatusForbidden,"INTAKE_FORBIDDEN","this medicine reminder is not shared with your account");return
 }
 writeJSON(w,http.StatusOK,item)
}
func(h *MedicineRegimenHandler)ConfirmIntake(w http.ResponseWriter,r *http.Request){
 current:=domusmw.GetUser(r.Context());if current==nil{writeError(w,http.StatusUnauthorized,"UNAUTHENTICATED","authentication required");return}
 var req struct{Status domainmedicine.IntakeStatus `json:"status"`;Notes string `json:"notes,omitempty"`}
 if err:=json.NewDecoder(r.Body).Decode(&req);err!=nil{writeError(w,http.StatusBadRequest,"INVALID_JSON","malformed intake confirmation");return}
 item,err:=h.service.ConfirmIntake(r.Context(),chi.URLParam(r,"intake_id"),current.ID,req.Status,req.Notes);if err!=nil{
  switch{case errors.Is(err,domainmedicine.ErrIntakeNotFound):writeError(w,http.StatusNotFound,"INTAKE_NOT_FOUND","medicine intake not found")
  case errors.Is(err,domainmedicine.ErrIntakeForbidden):writeError(w,http.StatusForbidden,"INTAKE_FORBIDDEN","only the assigned person can confirm this intake")
  case errors.Is(err,domainmedicine.ErrIntakeAlreadyResolved):writeError(w,http.StatusConflict,"INTAKE_ALREADY_RESOLVED","this intake has already been confirmed")
  case errors.Is(err,domainmedicine.ErrInvalidRegimen):writeError(w,http.StatusBadRequest,"INVALID_INTAKE","invalid intake status or notes")
  default:writeError(w,http.StatusInternalServerError,"INTAKE_CONFIRM_FAILED","could not confirm medicine intake")}
  return
 };writeJSON(w,http.StatusOK,item)
}
