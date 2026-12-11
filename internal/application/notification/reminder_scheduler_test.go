package notification

import (
    "testing"
    "time"

    "github.com/stretchr/testify/require"
)

func TestMaintenanceReminderThresholdUsesRomeCalendarDays(t *testing.T) {
    location:=mustRomeLocation()
    now:=time.Date(2026,time.December,11,23,30,0,0,location)
    cases:=[]struct{
        name string
        due time.Time
        want int
    }{
        {"thirty days",time.Date(2027,time.January,10,8,0,0,0,location),30},
        {"seven days",time.Date(2026,time.December,18,8,0,0,0,location),7},
        {"one day",time.Date(2026,time.December,12,8,0,0,0,location),1},
        {"same day",time.Date(2026,time.December,11,8,0,0,0,location),0},
        {"missed milestone",time.Date(2026,time.December,17,8,0,0,0,location),0},
        {"not a configured milestone",time.Date(2026,time.December,10,8,0,0,0,location),0},
    }
    for _,testCase:=range cases{
        t.Run(testCase.name,func(t *testing.T){
            require.Equal(t,testCase.want,maintenanceReminderThreshold(testCase.due,now))
        })
    }
}
