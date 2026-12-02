import React from 'react'
import {createRoot} from 'react-dom/client'
import './style.css'
import Shell from './Shell'

const container = document.getElementById('root')

const root = createRoot(container!)

root.render(
    <React.StrictMode>
        <Shell/>
    </React.StrictMode>
)
