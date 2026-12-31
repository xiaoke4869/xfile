import { useState } from 'react'
import { createRoot } from 'react-dom/client'
import { DayPicker,type DateRange } from 'react-day-picker'
import { zhCN } from 'react-day-picker/locale'
import 'react-day-picker/style.css'
import './task-calendar.css'
import { mountScrollbars } from '../scrollbars'

function scrollDays(element:HTMLDivElement|null){
 if(element)return mountScrollbars(element,'y')
}

export function mountCalendar(host:HTMLElement,value:DateRange|undefined,commit:(range?:DateRange)=>void){
 const root=createRoot(host)
 function Calendar(){
  const [draft,setDraft]=useState(value)
  return <>
   <div className="calendar-scroll" ref={scrollDays}>
    <DayPicker mode="range" selected={draft} resetOnSelect onSelect={setDraft}
     defaultMonth={value?.from} locale={zhCN} autoFocus
     labels={{labelNext:()=>'下个月',labelPrevious:()=>'上个月'}}/>
   </div>
   <div className="calendar-actions">
    <button className="text-button" onClick={()=>commit()}>清除日期</button>
    <button className="button primary" disabled={!draft?.from} onClick={()=>{
     if(draft?.from)commit({from:draft.from,to:draft.to||draft.from})
    }}>应用</button>
   </div>
  </>
 }
 root.render(<Calendar/>)
 return ()=>root.unmount()
}
